# NanoLingo

Небольшой переводчик для Windows: выделите текст, нажмите плашку **Translate** или **Ctrl+Alt+T**, и перевод появится в компактном окне. **Ctrl+Alt+S** переводит текст с области экрана (OCR встроенными средствами Windows).

Провайдеры: Google, MyMemory, Яндекс, DeepL, LibreTranslate.

## Установка
Скачайте `nanolingo.exe` из раздела [Releases](https://github.com/dosherrk/nanolingo/releases) и запустите.

## Обновления
Программа проверяет новые версии при запуске (можно отключить в настройках) и через меню трея («Проверить обновления»). Обновление скачивается с GitHub Releases, проверяется по SHA-256 и устанавливается с перезапуском.

## Сборка
```
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w -X main.appVersion=1.0.0" -o nanolingo.exe .
```
