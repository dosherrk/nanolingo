package main

// Lang — язык для комбобокса.
type Lang struct {
	Name string
	Code string // ISO 639-1, для DeepL маппится в translate.go
}

var Languages = []Lang{
	{"Русский", "ru"},
	{"Английский", "en"},
	{"Немецкий", "de"},
	{"Французский", "fr"},
	{"Испанский", "es"},
	{"Итальянский", "it"},
	{"Португальский", "pt"},
	{"Китайский", "zh"},
	{"Японский", "ja"},
	{"Корейский", "ko"},
	{"Турецкий", "tr"},
	{"Польский", "pl"},
	{"Голландский", "nl"},
	{"Шведский", "sv"},
	{"Украинский", "uk"},
	{"Казахский", "kk"},
	{"Узбекский", "uz"},
	{"Белорусский", "be"},
	{"Чешский", "cs"},
	{"Финский", "fi"},
	{"Греческий", "el"},
	{"Венгерский", "hu"},
	{"Румынский", "ro"},
	{"Болгарский", "bg"},
	{"Хорватский", "hr"},
	{"Сербский", "sr"},
	{"Словацкий", "sk"},
	{"Словенский", "sl"},
	{"Литовский", "lt"},
	{"Латышский", "lv"},
	{"Эстонский", "et"},
	{"Датский", "da"},
	{"Норвежский", "nb"},
	{"Индонезийский", "id"},
	{"Вьетнамский", "vi"},
	{"Тайский", "th"},
	{"Арабский", "ar"},
	{"Иврит", "he"},
	{"Персидский", "fa"},
	{"Хинди", "hi"},
}

var Providers = []struct {
	Name string
	Code string
}{
	{"Авто (лучший доступный)", "auto"},
	{"Google (без ключа)", "google"},
	{"MyMemory (без ключа)", "mymemory"},
	{"Yandex (по ключу)", "yandex"},
	{"DeepL (по ключу)", "deepl"},
	{"LibreTranslate", "libre"},
}

func LangIndex(code string) int {
	for i, l := range Languages {
		if l.Code == code {
			return i
		}
	}
	return 0
}

func ProviderIndex(code string) int {
	for i, p := range Providers {
		if p.Code == code {
			return i
		}
	}
	return 0
}
