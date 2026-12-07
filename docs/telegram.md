# Telegram

arrgo reads Telegram channels as a native source and downloads their files natively, through a
Telegram **user account** over MTProto (the gotd/td library). Bots cannot read channels they are not
admins of, and private channels only work with a user account, so this is not a bot.

## 1. Application credentials

1. Log in at <https://my.telegram.org> with the phone of the account → **API development tools**.
2. Create an application (any name). Note its `api_id` (a number) and `api_hash`.
3. Either put them in `config.yaml` (`telegram.api_id`, `telegram.api_hash`, or `ARRGO_TELEGRAM_API_ID`
   / `ARRGO_TELEGRAM_API_HASH`), or enter them in **Settings → Telegram** (step 1 of 3).
   Values from the configuration file win.

The Telegram page is a three-step wizard and shows one step at a time: **1** the application
credentials, **2** the account login, **3** the logged-in account. Once both credentials are saved they
are no longer shown; **Change api_id and api_hash** (step 2, before logging in) asks for them again.

## 2. Log in the account

**Settings → Telegram** (step 2 of 3):

1. Enter the phone number with its country code (`+34600000000`) → **Send the login code**.
2. Telegram sends a code to your Telegram apps (not SMS). Enter it → **Log in**.
3. If the account has two-step verification, enter its password.

The session is saved in `/config/telegram/main.session` (back it up to avoid logging in again; treat it
as a password: whoever has it can use the account). Logged in, the page only shows **Logged in as …** and
**Log out**. Log out ends the session on Telegram's side, deletes the file and goes back to step 1: the
api_hash is asked for again (the api_id is suggested). The **Health** page reports an account that stopped working.

Use an account you do not mind dedicating to this; reading many channels quickly can trigger
Telegram's flood limits (see below).

## 3. Add channels

**Settings → Connectors → Sources → Telegram channel**, with one of:

| Channel | Example |
| --- | --- |
| Public channel | `@channelname` or `https://t.me/channelname` |
| Private channel (invite link) | `https://t.me/+AbCdEf...` or `https://t.me/joinchat/AbCdEf...` — arrgo joins it |
| A channel the account is already in (private ones too) | its numeric id, e.g. `-1001234567890`; its Telegram Web address, e.g. `https://web.telegram.org/a/#-1001234567890`; or the link of any of its messages, e.g. `https://t.me/c/1234567890/42` |

Private channels have no `@name`. If the account is already a member, open the channel in Telegram Web
and copy the address from the browser, or use **Copy message link** on any message. Otherwise use an
invite link.

**Test** resolves the channel and reads its last message. Resolved channels are remembered in
`app.db`; their access hashes belong to your account and never leave your instance.

## How indexing works

- The first poll walks the **full history** of the channel, oldest first, 2000 messages per poll;
  while history is left the next poll starts a few seconds later (not after the source interval),
  and the following polls continue where the last one stopped (the cursor is the last message id).
- After that, **push updates** from Telegram trigger a poll as soon as something is posted; the poll
  interval of the source is only a fallback.
- Every message with a document becomes an item. The release name is the file name (or the first
  line of the caption when the file name says nothing, like `video.mp4`).
- Files bigger than 2 GB are usually posted in parts (`.7z.001`, `.7z.002`, `.partN.rar`): the parts
  of one release posted together become one item that references all its messages.
- Messages with the `#arrgo-index` tag and a `.tar.zst` file are index packs: they are not indexed
  as releases but imported as packs (see [packs](packs.md)).

## Downloads

References look like `tg://<channel_id>/<message>[,<message>...]` and are downloaded by arrgo itself
(no external client) into `/data/downloads/telegram/<channel>_<message>/`. Each part is fetched
again right before downloading (file references expire), downloads resume after a restart, and split
archives are unpacked by the normal pipeline.

## FloodWait

Telegram answers `FLOOD_WAIT_X` when an account makes too many requests. arrgo waits exactly the
time Telegram asks: the poller of the channel backs off (shown in **Settings → Connectors → Sources**), a
history walk keeps what it already read and continues later, and downloads wait and resume.
