// Package telegram makes Telegram channels (public and private) a native source and download
// client, through a Telegram *user account* over MTProto (github.com/gotd/td).
//
// Everything arrgo needs from Telegram goes through the API interface, so the source, the
// downloader and the web login are tested with Fake; GotdAPI is the real implementation.
// Access hashes are per account: they are kept locally and never leave the instance.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Errors of the login flow and the account state.
var (
	ErrNotConfigured  = errors.New("telegram api_id and api_hash are not configured")
	ErrNotAuthorized  = errors.New("the telegram account is not logged in")
	ErrPasswordNeeded = errors.New("two-step verification password required")
)

// Channel is a resolved channel (or supergroup) for this account.
type Channel struct {
	ID         int64
	AccessHash int64
	Title      string
	Username   string
}

// File is the document attached to a message.
type File struct {
	Name string
	Size int64
	MIME string
}

// Message is a channel message, with its document when it has one.
type Message struct {
	ID   int
	Date time.Time
	Text string
	File *File
}

// API is what arrgo uses from Telegram.
type API interface {
	// Configured reports whether api_id/api_hash are set.
	Configured() bool
	// Login flow.
	SendCode(ctx context.Context, phone string) (codeHash string, err error)
	SignIn(ctx context.Context, phone, code, codeHash string) error // ErrPasswordNeeded for 2FA
	Password(ctx context.Context, password string) error
	// Self returns the display name of the logged-in account or ErrNotAuthorized.
	Self(ctx context.Context) (string, error)
	LogOut(ctx context.Context) error
	// Resolve accepts @username, t.me links, invite links (joins the channel) and numeric ids.
	Resolve(ctx context.Context, ref string) (Channel, error)
	// History returns up to limit messages with an id above afterID, oldest first.
	History(ctx context.Context, ch Channel, afterID, limit int) ([]Message, error)
	// Messages returns the given messages (missing ones are skipped).
	Messages(ctx context.Context, ch Channel, ids []int) ([]Message, error)
	// Download writes the document of a message to path, resuming from offset bytes.
	Download(ctx context.Context, ch Channel, msgID int, path string, offset int64, progress func(done int64)) error
	// SendFile posts a document with a caption to a channel (index packs).
	SendFile(ctx context.Context, ch Channel, path, caption string) error
	// Updates delivers the id of channels with new messages (push updates).
	Updates() <-chan int64
}

var (
	reInvite   = regexp.MustCompile(`(?:t\.me|telegram\.me)/(?:\+|joinchat/)([A-Za-z0-9_-]+)`)
	reUserLink = regexp.MustCompile(`(?:t\.me|telegram\.me)/([A-Za-z0-9_]{4,})`)
	reUsername = regexp.MustCompile(`^@?([A-Za-z][A-Za-z0-9_]{3,})$`)
	// t.me/c/<id>/<msg>: the "copy link" of a message in a private channel.
	rePrivLink = regexp.MustCompile(`(?:t\.me|telegram\.me)/c/([0-9]+)`)
)

// RefKind classifies a channel reference typed by a user.
type RefKind int

const (
	RefInvalid RefKind = iota
	RefUsername
	RefInvite
	RefID
)

// ParseChannelRef splits a user reference into its kind and value.
func ParseChannelRef(ref string) (RefKind, string) {
	ref = strings.TrimSpace(ref)
	// Telegram Web (web.telegram.org/a/#-100123…, /k/#-123…, /#@name): the chat is after the "#".
	if strings.Contains(ref, "web.telegram.org") {
		if _, frag, ok := strings.Cut(ref, "#"); ok {
			ref = frag
		}
	}
	if m := rePrivLink.FindStringSubmatch(ref); m != nil {
		return RefID, strings.TrimLeft(m[1], "0")
	}
	if m := reInvite.FindStringSubmatch(ref); m != nil {
		return RefInvite, m[1]
	}
	if m := reUserLink.FindStringSubmatch(ref); m != nil {
		return RefUsername, m[1]
	}
	if m := reUsername.FindStringSubmatch(ref); m != nil {
		return RefUsername, m[1]
	}
	// Bot API style ids are -100<channel id>; Telegram Web K shows -<channel id>.
	id := ref
	if rest, ok := strings.CutPrefix(id, "-100"); ok {
		id = rest
	} else {
		id = strings.TrimPrefix(id, "-")
	}
	if id, err := strconv.ParseInt(id, 10, 64); err == nil && id > 0 {
		return RefID, strconv.FormatInt(id, 10)
	}
	return RefInvalid, ""
}

// MessageRef builds the SourceRef of messages: tg://<channel_id>/<msg>[,<msg>...].
func MessageRef(channelID int64, ids ...int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return fmt.Sprintf("tg://%d/%s", channelID, strings.Join(parts, ","))
}

// ParseMessageRef reads tg://<channel_id>/<msg>[,<msg>...].
func ParseMessageRef(ref string) (int64, []int, error) {
	rest, ok := strings.CutPrefix(ref, "tg://")
	if !ok {
		return 0, nil, fmt.Errorf("not a telegram reference: %q", ref)
	}
	chs, msgs, ok := strings.Cut(rest, "/")
	if !ok {
		return 0, nil, fmt.Errorf("bad telegram reference: %q", ref)
	}
	ch, err := strconv.ParseInt(chs, 10, 64)
	if err != nil {
		return 0, nil, fmt.Errorf("bad channel in %q", ref)
	}
	var ids []int
	for _, m := range strings.Split(msgs, ",") {
		id, err := strconv.Atoi(m)
		if err != nil {
			return 0, nil, fmt.Errorf("bad message id in %q", ref)
		}
		ids = append(ids, id)
	}
	return ch, ids, nil
}
