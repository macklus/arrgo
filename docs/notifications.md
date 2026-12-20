# Notifications

arrgo can tell you when something happens. Configure notifiers in **Settings → Notifications**
(admin), tick the events each one receives and use **Test** to send a test message.

| Event | When |
| --- | --- |
| `grab` | A release was sent to a download client. |
| `import` | A file was imported into the library. |
| `upgrade` | A better file replaced an existing one. |
| `failure` | A download or import failed (the release is blocklisted). |
| `health` | A health check started failing (see [troubleshooting](troubleshooting.md)). |
| `request` | A user request needs approval or changed (iteration 7). |

| Notifier | Settings |
| --- | --- |
| Telegram bot | Bot token from [@BotFather](https://t.me/BotFather) and the chat id (your user id, or a group/channel where the bot is a member). This is a bot, unrelated to the Telegram source account. |
| Discord | Channel webhook URL (Channel settings → Integrations → Webhooks). |
| ntfy | Server (default `https://ntfy.sh`), topic, optional access token. Failures and health problems are sent with high priority. |
| Gotify | Server URL and an application token. |
| Email | SMTP host, port (587), optional user and password (STARTTLS when offered), from and to (comma separated). |
| Webhook | URL receiving `POST` JSON `{"type","title","message","time"}`, optional extra header `Name: value`. |
| Script | A program inside `/config/scripts` (its name or a path inside that folder; anything else is refused), run with `ARRGO_EVENT_TYPE`, `ARRGO_EVENT_TITLE` and `ARRGO_EVENT_MESSAGE` (30 s timeout). |

Notifications are sent in the background; failures are logged and never block downloads.
