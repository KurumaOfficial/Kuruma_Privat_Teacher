# Запуск KURUMA Tutor на Debian

Приложение отдаёт интерфейс и API одним бинарником. По умолчанию Go слушает только `127.0.0.1:8080`. Caddy завершает TLS на `ivankhm.com` и передаёт запросы приложению. Подготовьте сервер с рабочими DNS-записями и входящими портами 80 и 443. В архиве выпуска есть бинарники для `x86_64` и `aarch64`.

## 1. Приватный Google Sheets

1. В Google Cloud откройте выделенный проект и включите [Google Sheets API](https://console.cloud.google.com/apis/library/sheets.googleapis.com).
2. Создайте service account для KURUMA Tutor. Для доступа к одному файлу ему не нужны роли проекта или domain-wide delegation. На внешнем сервере используйте доступный вам способ ADC. Если используете JSON-ключ, сохраните его в защищённом месте как `google-sheets.json`. [Создание service account](https://docs.cloud.google.com/iam/docs/service-accounts-create) · [Управление ключами](https://docs.cloud.google.com/iam/docs/keys-create-delete).
3. В [таблице Ivankhm](https://docs.google.com/spreadsheets/d/1Gf7CA-UKz7vD5GX1VLsglGjJeZj2xpSuPSgnvoIgv7w/edit) добавьте email service account как редактора именно этого файла. Доступ по ссылке оставьте ограниченным.
4. Положите ключ в `/etc/kuruma/google-sheets.json` с владельцем root и правами 0600. systemd передаст его процессу через `LoadCredential`.

В тесте с реальным API укажите **другую, отдельную приватную таблицу**. Тест создаёт схему и сохраняет одну тестовую блокировку для проверки восстановления после перезапуска.

```sh
KT_LIVE_SMOKE=1 KT_TEST_SPREADSHEET_ID='идентификатор_тестовой_таблицы' \
  GOOGLE_APPLICATION_CREDENTIALS='/полный/путь/google-sheets.json' \
  go test -count=1 ./internal/store -run '^TestLiveSheets$' -v
```

## 2. Копирование файлов

На сервере установите Caddy и CA-сертификаты из доверенного репозитория. Распакуйте архив и выполните из его каталога команды ниже. Для `aarch64` подставьте `bin/arm64/kuruma` вместо `bin/amd64/kuruma`.

```sh
sudo adduser --system --group --home /opt/kuruma --no-create-home kuruma
sudo install -d -m 0755 /opt/kuruma
sudo install -d -m 0700 /etc/kuruma
sudo install -m 0755 bin/amd64/kuruma /opt/kuruma/kuruma
sudo install -m 0600 .env.example /etc/kuruma/kuruma.env
sudo install -m 0600 /путь/к/google-sheets.json /etc/kuruma/google-sheets.json
sudo install -m 0644 deploy/kuruma.service /etc/systemd/system/kuruma.service
```

Сгенерируйте парольный хэш и два независимых секрета. Вставьте значения в `/etc/kuruma/kuruma.env` под соответствующими именами. Значения хранятся на сервере. `BOOKING_SECRET` используется для идентификаторов повторных запросов, поэтому сохраняйте его при обновлении и откате.

```sh
/opt/kuruma/kuruma hash-password
/opt/kuruma/kuruma secret
/opt/kuruma/kuruma secret
sudoedit /etc/kuruma/kuruma.env
```

Если заполнить `CONTACT_EMAIL`, на публичной странице появится контактная ссылка. Если отправляете почту, задайте `SMTP_ADDR`, `SMTP_FROM`, режим `SMTP_TLS=tls` или `starttls` и данные SMTP, если поставщик требует вход. Уведомления о записи отправляются только ученику, который указал email.

## 3. Telegram

Создайте новый токен для бота через [BotFather](https://t.me/BotFather), если предыдущий уже передавался в переписке. Назначьте получателем свой приватный чат. Как узнать ID чата без добавления стороннего бота:

1. Сгенерируйте короткоживущий код командой `/opt/kuruma/kuruma secret`.
2. Напишите своему боту в Telegram `/start ВАШ_КОД`.
3. Локально задайте `TELEGRAM_BOT_TOKEN` и `TELEGRAM_PAIR_CODE` через скрытый ввод, затем запустите команду. Она выводит только числовой ID совпавшего приватного чата.

```bash
read -rsp 'Telegram bot token: ' TELEGRAM_BOT_TOKEN; printf '\n'
read -rsp 'Telegram pairing code: ' TELEGRAM_PAIR_CODE; printf '\n'
export TELEGRAM_BOT_TOKEN TELEGRAM_PAIR_CODE
/opt/kuruma/kuruma telegram-chat
unset TELEGRAM_BOT_TOKEN TELEGRAM_PAIR_CODE
```

Заполните `TELEGRAM_BOT_TOKEN` и `TELEGRAM_CHAT_ID` в файле окружения systemd. В Telegram приходят новая запись и отмена с датой, временем и ссылкой в кабинет. Телефон и email остаются в кабинете. Активный webhook мешает получению обновлений командой `telegram-chat`. В таком случае укажите уже известный Chat ID. [Telegram Bot API](https://core.telegram.org/bots/api).

Приложение повторяет ошибки доставки по очереди в Sheets, до шести попыток. Если внешний транспорт успел принять сообщение перед остановкой процесса, может прийти повтор. Письма и Telegram необязательны для сохранения бронирования.

## 4. Миграция и старт

Остановите старый экземпляр приложения перед запуском миграции, если он уже работает. Команда добавляет служебные листы в таблицу Ivankhm и проверяет схему v2. Если вы выбрали другой файл, укажите его идентификатор здесь и в `/etc/kuruma/kuruma.env`.

```sh
sudo env GOOGLE_SPREADSHEET_ID=1Gf7CA-UKz7vD5GX1VLsglGjJeZj2xpSuPSgnvoIgv7w \
  GOOGLE_APPLICATION_CREDENTIALS=/etc/kuruma/google-sheets.json /opt/kuruma/kuruma bootstrap
sudo systemctl daemon-reload
sudo systemctl enable --now kuruma
curl -fsS http://127.0.0.1:8080/api/v1/health
curl -fsS http://127.0.0.1:8080/api/v1/ready
```

Добавьте блок из `deploy/Caddyfile` в конфигурацию Caddy. Если сервер уже обслуживает другие домены, добавьте блок к существующим. Если перед Caddy работает Cloudflare или другой CDN, настройте доверенные прокси по их опубликованным сетям и проверяемый заголовок IP клиента. В шаблоне `X-Real-IP` формирует Caddy по своему `client_ip`. Прямой доступ к Go остаётся локальным. [Настройки reverse proxy Caddy](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy).

```sh
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
curl -fsS https://ivankhm.com/api/v1/ready
```

Проверьте публичный календарь и вход на [ivankhm.com/admin](https://ivankhm.com/admin). Рабочий тест заявок и уведомлений выполняйте на отдельной таблице с тестовыми контактами и настройками доставки. `journalctl -u kuruma` показывает ошибки хранилища и типы ошибок уведомлений. Сервер не пишет контактные поля или токены в журналы.

## Резервная копия и откат

- Перед изменением схемы остановите писателя и сделайте приватную копию всей таблицы через **Файл → Создать копию**, включая скрытый лист ревизии. Проверьте содержимое копии и сохраните идентификатор отдельно от ключей.
- Перед обновлением сохраните предыдущий бинарник. Для отката на версию с той же схемой остановите service unit, замените бинарник, запустите его и проверьте readiness. Используйте тот же `BOOKING_SECRET`.
- Для отката на бинарник со старой схемой используйте отдельную копию таблицы соответствующей версии. Проверьте расхождения с текущими данными, особенно бронирования и уведомления после даты резервной копии. Назначьте приложению ID проверенного файла и убедитесь, что прежний процесс полностью остановлен.
- Для Docker на Debian сборка выполняется через `docker build -t kuruma-tutor .`. Запускайте один контейнер с `--network host` для loopback Caddy и передавайте окружение и доступный пользователю контейнера JSON-ключ как read-only mount. Используйте либо контейнер, либо systemd unit для бинарника.
