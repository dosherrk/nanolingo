// Package main — логика переводчиков (чистый Go, без Win32).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"

// TranslateResult — перевод и имя переводчика, который его выполнил.
type TranslateResult struct {
	Text     string
	Provider string
	Note     string // пояснение, если сработал запасной переводчик
}

// Translate переводит текст. provider = "auto" — перебирает доступные переводчики по очереди.
// Если выбранный переводчик не отвечает, автоматически пробует запасные.
func Translate(provider, text, sourceLang, targetLang string, cfg *Config) (TranslateResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return TranslateResult{}, fmt.Errorf("пустой текст")
	}
	if sourceLang == "" {
		sourceLang = "auto"
	}

	if provider == "auto" {
		var fails []string
		for _, p := range autoChain(cfg) {
			out, err := translateWith(p, text, sourceLang, targetLang, cfg)
			if err == nil {
				return TranslateResult{Text: out, Provider: p}, nil
			}
			fails = append(fails, shortError(err))
		}
		if len(fails) == 0 {
			return TranslateResult{}, fmt.Errorf("нет доступных переводчиков")
		}
		return TranslateResult{}, fmt.Errorf("ни один переводчик не ответил: %s", strings.Join(fails, " · "))
	}

	out, err := translateWith(provider, text, sourceLang, targetLang, cfg)
	if err == nil {
		return TranslateResult{Text: out, Provider: provider}, nil
	}
	// Запасной вариант
	for _, p := range autoChain(cfg) {
		if p == provider {
			continue
		}
		if out2, err2 := translateWith(p, text, sourceLang, targetLang, cfg); err2 == nil {
			return TranslateResult{
				Text:     out2,
				Provider: p,
				Note:     shortError(err),
			}, nil
		}
	}
	return TranslateResult{}, err
}

// autoChain — переводчики, которые можно использовать автоматически (с учётом настроек).
func autoChain(cfg *Config) []string {
	chain := []string{"google", "mymemory"}
	if strings.TrimSpace(cfg.YandexKey) != "" {
		chain = append(chain, "yandex")
	}
	if strings.TrimSpace(cfg.LibreKey) != "" ||
		(strings.TrimSpace(cfg.LibreURL) != "" && !strings.Contains(cfg.LibreURL, "libretranslate.com")) {
		chain = append(chain, "libre")
	}
	if strings.TrimSpace(cfg.DeepLKey) != "" {
		chain = append(chain, "deepl")
	}
	return chain
}

func translateWith(p, text, sl, tl string, cfg *Config) (string, error) {
	switch p {
	case "google":
		return translateGoogle(text, sl, tl)
	case "mymemory":
		return translateMyMemory(text, sl, tl)
	case "yandex":
		return translateYandex(text, sl, tl, cfg.YandexKey)
	case "deepl":
		return translateDeepL(text, sl, tl, cfg.DeepLKey)
	case "libre":
		return translateLibre(text, sl, tl, cfg.LibreURL, cfg.LibreKey)
	}
	return "", fmt.Errorf("неизвестный переводчик: %s", p)
}

func providerTitle(code string) string {
	switch code {
	case "google":
		return "Google"
	case "mymemory":
		return "MyMemory"
	case "yandex":
		return "Yandex"
	case "deepl":
		return "DeepL"
	case "libre":
		return "LibreTranslate"
	}
	return code
}

func shortError(err error) string {
	s := err.Error()
	if utf8.RuneCountInString(s) > 110 {
		r := []rune(s)
		return string(r[:110]) + "…"
	}
	return s
}

// splitText режет длинный текст на куски не длиннее max байт, стараясь резать по пробелам и знакам.
func splitText(text string, max int) []string {
	var out []string
	for len(text) > max {
		cut := strings.LastIndexAny(text[:max], ".!?\n ")
		if cut <= 0 {
			cut = max
		}
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		if s := strings.TrimSpace(text[:cut]); s != "" {
			out = append(out, s)
		}
		text = strings.TrimSpace(text[cut:])
	}
	if s := strings.TrimSpace(text); s != "" {
		out = append(out, s)
	}
	return out
}

// httpStatusError переводит HTTP-код в понятное сообщение.
func httpStatusError(name string, code int, body string) error {
	switch {
	case code == 429:
		return fmt.Errorf("%s: слишком много запросов (429), попробуйте через минуту", name)
	case code == 403:
		return fmt.Errorf("%s: доступ запрещён (403), проверьте ключ", name)
	case code == 451:
		return fmt.Errorf("%s: сервис недоступен в вашем регионе (451)", name)
	case code == 456:
		return fmt.Errorf("%s: исчерпан лимит символов (456)", name)
	case code >= 500:
		return fmt.Errorf("%s: сервер временно недоступен (%d)", name, code)
	}
	return fmt.Errorf("%s: ошибка %d %s", name, code, truncate(body, 120))
}

// --- Google (без ключа) ---

func translateGoogle(text, sl, tl string) (string, error) {
	if sl == "" {
		sl = "auto"
	}
	var parts []string
	for _, c := range splitText(text, 1500) {
		r, err := googleChunk(c, sl, tl)
		if err != nil {
			return "", err
		}
		parts = append(parts, r)
	}
	return strings.Join(parts, " "), nil
}

func googleChunk(text, sl, tl string) (string, error) {
	form := url.Values{}
	form.Set("q", text)
	clients := []string{"gtx", "dict-chrome-ex"}

	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 800 * time.Millisecond)
		}
		u := "https://translate.googleapis.com/translate_a/single?client=" + clients[attempt%2] +
			"&sl=" + url.QueryEscape(sl) + "&tl=" + url.QueryEscape(tl) + "&dt=t"
		req, err := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
		req.Header.Set("User-Agent", userAgent)

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("Google: нет соединения с сервером")
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = httpStatusError("Google", resp.StatusCode, string(body))
			continue
		}
		if resp.StatusCode != 200 {
			return "", httpStatusError("Google", resp.StatusCode, string(body))
		}
		return parseGoogle(body)
	}
	return "", lastErr
}

// parseGoogle разбирает ответ вида [[["перевод","оригинал",null,null,10],...],...].
// Элементы бывают разных типов (строки, null, числа), поэтому читаем как interface{}.
func parseGoogle(body []byte) (string, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil || len(raw) == 0 {
		return "", fmt.Errorf("Google: неожиданный ответ")
	}
	var chunks []interface{}
	if err := json.Unmarshal(raw[0], &chunks); err != nil {
		return "", fmt.Errorf("Google: неожиданный ответ")
	}
	var sb strings.Builder
	for _, c := range chunks {
		arr, ok := c.([]interface{})
		if !ok || len(arr) == 0 {
			continue
		}
		if s, ok := arr[0].(string); ok {
			sb.WriteString(s)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", fmt.Errorf("Google: пустой перевод")
	}
	return out, nil
}

// --- MyMemory (без ключа, лимит ~500 байт на запрос) ---

func translateMyMemory(text, sl, tl string) (string, error) {
	src := sl
	if src == "" || src == "auto" {
		src = "en"
		for _, r := range text {
			if r >= 0x0400 && r <= 0x04FF {
				src = "ru"
				break
			}
		}
	}
	if src == tl {
		return text, nil
	}
	var parts []string
	for _, c := range splitText(text, 400) {
		r, err := myMemoryChunk(c, src, tl)
		if err != nil {
			return "", err
		}
		parts = append(parts, r)
	}
	return strings.Join(parts, " "), nil
}

func myMemoryChunk(text, src, tl string) (string, error) {
	params := url.Values{}
	params.Set("q", text)
	params.Set("langpair", src+"|"+tl)
	req, err := http.NewRequest("GET", "https://api.mymemory.translated.net/get?"+params.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("MyMemory: нет соединения с сервером")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", httpStatusError("MyMemory", resp.StatusCode, string(body))
	}
	var out struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		ResponseStatus interface{} `json:"responseStatus"` // бывает число или строка
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("MyMemory: неожиданный ответ")
	}
	status := fmt.Sprint(out.ResponseStatus)
	if status != "200" {
		if status == "429" || strings.Contains(strings.ToUpper(out.ResponseData.TranslatedText), "USED ALL AVAILABLE") {
			return "", fmt.Errorf("MyMemory: дневной лимит исчерпан, попробуйте позже")
		}
		return "", fmt.Errorf("MyMemory: ошибка %s", status)
	}
	return out.ResponseData.TranslatedText, nil
}

// --- Yandex Cloud Translate v2 (нужен API-ключ Yandex Cloud) ---

func translateYandex(text, sl, tl, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("Yandex: нужен API-ключ (Настройки)")
	}
	body := map[string]interface{}{
		"targetLanguageCode": tl,
		"texts":              []string{text},
	}
	if sl != "" && sl != "auto" {
		body["sourceLanguageCode"] = sl
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", "https://translate.api.cloud.yandex.net/translate/v2/translate", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Api-Key "+key)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("Yandex: нет соединения с сервером")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		if resp.StatusCode == 401 {
			return "", fmt.Errorf("Yandex: неверный API-ключ (401)")
		}
		return "", httpStatusError("Yandex", resp.StatusCode, string(raw))
	}
	var out struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Translations) == 0 {
		return "", fmt.Errorf("Yandex: неожиданный ответ")
	}
	return out.Translations[0].Text, nil
}

// --- DeepL (по ключу; из России сервис недоступен — ошибка 451) ---

func deeplEndpoint(key string) string {
	if strings.HasSuffix(strings.TrimSpace(key), ":fx") {
		return "https://api-free.deepl.com/v2/translate"
	}
	return "https://api.deepl.com/v2/translate"
}

func deeplLang(code string) string {
	code = strings.TrimSpace(code)
	if code == "" || strings.EqualFold(code, "auto") {
		return ""
	}
	switch strings.ToUpper(code) {
	case "EN":
		return "EN-US"
	case "PT":
		return "PT-PT"
	}
	return strings.ToUpper(code)
}

func translateDeepL(text, sl, tl, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("DeepL: нужен API-ключ (Настройки)")
	}
	form := url.Values{}
	form.Set("text", text)
	form.Set("target_lang", deeplLang(tl))
	if s := deeplLang(sl); s != "" {
		form.Set("source_lang", s)
	}
	req, err := http.NewRequest("POST", deeplEndpoint(key), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+key)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("DeepL: нет соединения с сервером")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		if resp.StatusCode == 451 {
			return "", fmt.Errorf("DeepL: недоступен в вашем регионе (451). Выберите другой переводчик")
		}
		return "", httpStatusError("DeepL", resp.StatusCode, string(body))
	}
	var out struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &out); err != nil || len(out.Translations) == 0 {
		return "", fmt.Errorf("DeepL: неожиданный ответ")
	}
	return out.Translations[0].Text, nil
}

// --- LibreTranslate (свой сервер или сервер с ключом) ---

func translateLibre(text, sl, tl, baseURL, key string) (string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "", fmt.Errorf("LibreTranslate: укажите адрес сервера (Настройки)")
	}
	src := sl
	if src == "" {
		src = "auto"
	}
	payload := map[string]string{"q": text, "source": src, "target": tl, "format": "text"}
	if k := strings.TrimSpace(key); k != "" {
		payload["api_key"] = k
	}
	data, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", baseURL+"/translate", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("LibreTranslate: нет соединения с сервером")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		if resp.StatusCode == 403 {
			return "", fmt.Errorf("LibreTranslate: нужен API-ключ (403)")
		}
		return "", httpStatusError("LibreTranslate", resp.StatusCode, string(body))
	}
	var out struct {
		TranslatedText string `json:"translatedText"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.TranslatedText == "" {
		return "", fmt.Errorf("LibreTranslate: неожиданный ответ")
	}
	return out.TranslatedText, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
