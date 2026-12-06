# Packs

Packs let a group of friends share work: what a Telegram channel contains (**index packs**) and
provider metadata (**metadata packs**, see the second part). A pack is a `tar.zst` file with a
`manifest.json` and an `items.ndjson`, and the manifest is signed with the publisher's ed25519 key.
The database itself is never shared.

## Your publisher identity

On first start arrgo creates a signing key in `/config/keys/ed25519` (back it up: it is your
identity as a publisher). **Settings → Packs** shows your publisher name (editable; default
`arrgo@<hostname>`) and the key **fingerprint**. Friends compare the fingerprint over a channel they
trust before trusting your packs.

## Index packs

An index pack holds the items of one Telegram channel: release names, sizes, dates and message
references `tg://<channel_id>/<message>`. Channel ids are global; **access hashes are not included**
(they belong to each account), so every friend must be able to read the channel with their own
account.

### Export

**Settings → Packs → Export an index pack**: choose a Telegram source and either *Full* (everything
indexed) or a *delta* (only what was indexed after your previous export). The file lands in
`/config/packs/outgoing/index-<channel>-<from>-<to>.tar.zst` and can be downloaded from the list.

Distribution:

- tick **Post it to the channel** (or press **Post to the channel** later): the pack is uploaded to the
  channel itself with the `#arrgo-index` tag; the account needs permission to post there;
- or give the file to your friends, or put it on any web server and share the URL.

### Import

- **Settings → Packs → Import an index pack**: upload the file or give its URL.
- Packs posted to a channel with `#arrgo-index` are detected by the channel's poller automatically.

Before anything is merged, arrgo checks:

1. **Signature and integrity**: the manifest signature and the hash of `items.ndjson`.
2. **Publisher (trust on first use)**: the first pack of a publisher records its name and key. A pack
   claiming a known name with a different key is refused (impersonation). Packs you upload or fetch by
   URL trust their publisher at once; packs found in a channel from an unknown publisher wait in
   **Received packs** until you press **Trust and import** (or **Reject**). In **Publishers** each
   publisher's trust is `auto` (import their packs), `ask` (wait for you) or `blocked`.
3. **Channel**: you must have the channel as a Telegram source; references to other channels are refused.
4. **Sampling**: 5 random items are fetched over MTProto with your account, and their file name and
   size must match the pack.

Then the items are parsed with your own parser and merged into `index.db` (duplicates are ignored)
and the source's cursor jumps to the pack's last message, so your poller only reads what came after.

## Metadata packs (planned, iteration 9)

One friend runs an instance in `mode: metanode` that maintains a provider (TMDB...) and publishes
signed packs; the others import them and resolve metadata without calling the provider.
