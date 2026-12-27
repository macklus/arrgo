# Telegram

arrgo reads Telegram channels as a native source and downloads their files natively, through a
Telegram **user account** over MTProto (the gotd/td library). Bots cannot read channels they are not
admins of, and private channels only work with a user account, so this is not a bot.

Telegram has its own page: **Settings → Download sources → Telegram**. It lists your **accounts** and
your **channels** in two tables, each with its button: **+ Add account** and **+ Add channel**. A
channel is read with one of the accounts, so add an account first (until then **+ Add channel** is
greyed out). Use several accounts when your channels are spread over them, for example a personal
account in some private channels and another one in others.

## 1. Application credentials

1. Log in at <https://my.telegram.org> with the phone of an account → **API development tools**.
2. Create an application (any name). Note its `api_id` (a number) and `api_hash`.

Every account asks for an application. Several accounts can share one. If `config.yaml` has one
(`telegram.api_id`, `telegram.api_hash`, or `ARRGO_TELEGRAM_API_ID` / `ARRGO_TELEGRAM_API_HASH`), the
fields can be left empty and that application is used.

## 2. Add and log in an account

**+ Add account**:

1. Give it a name (shown only in arrgo), its phone number with the country code (`+34600000000`) and
   the application → **Send the login code**.
2. Telegram sends a code to the apps where the account is open (not SMS). Enter it → **Log in**.
3. If the account has two-step verification, enter its password.

Each account has its session file in `/config/telegram/` (`account-<id>.session`; the account of
versions before several accounts keeps `main.session`). Back them up to avoid logging in again, and
treat them as passwords: whoever has one can use the account.

The accounts table shows each account's state: **Logged in** (as which Telegram user), **Not logged
in** or an error. The page of an account (its name) has the login steps while it is not logged in,
and its name and application can be changed there; logged in, it lists the channels it reads and has
**+ Add a channel with this account**, **Log out** (ends the session on Telegram's side and deletes
its file; the account stays, ready to log in again) and **Delete account**. An account that still
reads channels cannot be deleted: delete them or move them to another account first. The **Health**
page reports an account that stopped working.

Use accounts you do not mind dedicating to this; reading many channels quickly can trigger
Telegram's flood limits (see below).

## 3. Add channels

**+ Add channel**, choose the **account** that reads it, and the channel, with one of:

| Channel | Example |
| --- | --- |
| Public channel | `@channelname` or `https://t.me/channelname` |
| Private channel (invite link) | `https://t.me/+AbCdEf...` or `https://t.me/joinchat/AbCdEf...` — the account joins it |
| A channel the account is already in (private ones too) | its numeric id, e.g. `-1001234567890`; its Telegram Web address, e.g. `https://web.telegram.org/a/#-1001234567890`; or the link of any of its messages, e.g. `https://t.me/c/1234567890/42` |

Private channels have no `@name`. If the account is already a member, open the channel in Telegram Web
and copy the address from the browser, or use **Copy message link** on any message. Otherwise use an
invite link.

**Test** resolves the channel and reads its last message. The channels table shows the account of
each channel. Resolved channels are remembered in `app.db`, per account; their access hashes belong to
that account and never leave your instance.

## How indexing works

- The first poll walks the **full history** of the channel, oldest first, 2000 messages per poll;
  while history is left the next poll starts a few seconds later (not after the source interval),
  and the following polls continue where the last one stopped (the cursor is the last message id).
- After that, **push updates** from Telegram trigger a poll as soon as something is posted; the poll
  interval of the source is only a fallback.
- Every message with a document becomes an item. The release name is the file name (or the first
  line of the caption when the file name says nothing, like `video.mp4`).
- Files bigger than 2 GB are usually posted in parts (`.7z.001`, `.7z.002`, `.partN.rar`, or a video
  cut in plain pieces, `.mkv.001`): the parts of one release become one item that references all
  its messages. While parts may still be arriving (the newest one is less than 10 minutes old, or the
  2000-message page ended on it) the release is left for the next poll, so a poll in the middle of
  the posting never splits it.
- A video posted without a file name is named after its message and its type
  (`message-123.mp4`); its release name comes from the caption.
- Each message is indexed once. Like every indexed item, one that matches nothing in your library
  is dropped after `index.retention_days` (180), even if it is still in the channel.
- Messages with the `#arrgo-index` tag and a `.tar.zst` file are index packs: they are not indexed
  as releases but imported as packs (see [packs](packs.md)).

## Downloads

References look like `tg://<channel_id>/<message>[,<message>...]` and are downloaded by arrgo itself
(no external client) into `/data/downloads/telegram/<channel>_<message>/`, with the account that
read the channel. Each part is fetched
again right before downloading (file references expire), downloads resume after a restart from the
last complete block (a `.part.ok` file next to each `.part` records it: blocks arrive out of order,
so the size of the `.part` says nothing about holes), split archives are unpacked and videos cut in
pieces joined by the normal pipeline.

- Two Telegram downloads run at a time; the others wait in the queue ("waiting for another
  Telegram download to finish").
- A network, disk or Telegram error is not a failure: the download is tried again after a growing
  pause (30 seconds up to 15 minutes, again and again), and the queue shows why it waits
  ("retrying at 18:05: …"). It is never blocklisted or deleted for that, because the channel's copy
  is often the only one. Only a message that is gone from the channel, or has no file any more,
  fails the download. **Cancel** in the queue stops it.

## FloodWait

Telegram answers `FLOOD_WAIT_X` when an account makes too many requests. arrgo waits exactly the
time Telegram asks: the poller of the channel backs off (shown in **Settings → Download sources → Telegram**), a
history walk keeps what it already read and continues later, and downloads wait and resume.
