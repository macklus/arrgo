package libretro

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ROM is one file of a DAT entry: a cartridge dump, a disc track or an archive.
type ROM struct {
	Name   string
	Size   int64
	CRC    string // upper-case hex
	MD5    string // upper-case hex
	SHA1   string // upper-case hex
	Serial string
}

// DATGame is one `game ( ... )` block of a clrmamepro DAT. No-Intro and Redump DATs fill Name,
// Region, Serial and ROMs; libretro metadat files key their values (ReleaseYear, Developer,
// Publisher, Genre) by Comment plus a ROM crc or serial; the rich libretro DATs (PlayStation,
// GameCube, Wii...) put a synopsis in Description.
type DATGame struct {
	Name        string
	Description string
	Comment     string
	Region      string
	Serial      string
	ReleaseYear string // "releaseyear", or "year" in older DATs
	Developer   string
	Publisher   string // "publisher", or "manufacturer" in older DATs
	Genre       string
	ROMs        []ROM
}

// ParseDAT reads a whole clrmamepro DAT. Large DATs should use ParseDATFunc, which keeps one
// entry in memory at a time.
func ParseDAT(r io.Reader) ([]DATGame, error) {
	var out []DATGame
	err := ParseDATFunc(r, func(g DATGame) error {
		out = append(out, g)
		return nil
	})
	return out, err
}

// ParseDATFunc stream-parses a clrmamepro DAT and calls fn for every game (or machine) entry.
// The header block and unknown blocks are skipped; values may be quoted (with \" and \\
// escapes) or bare words. An error from fn stops the parse and is returned.
func ParseDATFunc(r io.Reader, fn func(DATGame) error) error {
	t := &tokenizer{r: bufio.NewReaderSize(r, 64<<10), line: 1}
	for {
		kind, word, err := t.next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if kind != tokWord {
			return t.errorf("expected a block name, got %q", tokenText(kind, word))
		}
		if word == "<?xml" || strings.HasPrefix(word, "<") {
			return errors.New("libretro: XML DATs are not supported")
		}
		kind, _, err = t.next()
		if err != nil {
			return t.wrapEOF(err)
		}
		if kind != tokOpen {
			return t.errorf("expected ( after %q", word)
		}
		switch word {
		case "game", "machine":
			g, err := t.parseGame()
			if err != nil {
				return err
			}
			if err := fn(g); err != nil {
				return err
			}
		default:
			if err := t.skipBlock(); err != nil {
				return err
			}
		}
	}
}

const (
	tokWord = iota // a bare word or a quoted string
	tokOpen
	tokClose
)

func tokenText(kind int, word string) string {
	switch kind {
	case tokOpen:
		return "("
	case tokClose:
		return ")"
	}
	return word
}

type tokenizer struct {
	r    *bufio.Reader
	line int
	buf  []byte
}

func (t *tokenizer) errorf(format string, args ...any) error {
	return fmt.Errorf("libretro: DAT line %d: %s", t.line, fmt.Sprintf(format, args...))
}

func (t *tokenizer) wrapEOF(err error) error {
	if err == io.EOF {
		return t.errorf("unexpected end of file")
	}
	return err
}

// next returns the next token. Quoted strings are returned unquoted and unescaped.
func (t *tokenizer) next() (int, string, error) {
	for {
		b, err := t.r.ReadByte()
		if err != nil {
			return 0, "", err
		}
		switch b {
		case '\n':
			t.line++
			continue
		case ' ', '\t', '\r', '\f', '\v':
			continue
		case '(':
			return tokOpen, "", nil
		case ')':
			return tokClose, "", nil
		case '"':
			s, err := t.quoted()
			return tokWord, s, err
		}
		t.buf = append(t.buf[:0], b)
		for {
			c, err := t.r.ReadByte()
			if err == io.EOF {
				break
			}
			if err != nil {
				return 0, "", err
			}
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '(' || c == ')' {
				_ = t.r.UnreadByte()
				break
			}
			t.buf = append(t.buf, c)
		}
		return tokWord, string(t.buf), nil
	}
}

func (t *tokenizer) quoted() (string, error) {
	t.buf = t.buf[:0]
	for {
		c, err := t.r.ReadByte()
		if err != nil {
			return "", t.wrapEOF(err)
		}
		switch c {
		case '"':
			return string(t.buf), nil
		case '\n':
			t.line++
		case '\\':
			n, err := t.r.ReadByte()
			if err != nil {
				return "", t.wrapEOF(err)
			}
			if n != '"' && n != '\\' {
				t.buf = append(t.buf, '\\') // keep unknown escapes as they are
			}
			c = n
		}
		t.buf = append(t.buf, c)
	}
}

// skipBlock consumes tokens up to the ) that closes the block just opened.
func (t *tokenizer) skipBlock() error {
	depth := 1
	for depth > 0 {
		kind, _, err := t.next()
		if err != nil {
			return t.wrapEOF(err)
		}
		switch kind {
		case tokOpen:
			depth++
		case tokClose:
			depth--
		}
	}
	return nil
}

// pairs reads `key value` and `key ( ... )` items up to the closing ). It calls value for
// scalar items and block for nested ones (block must consume the nested block).
func (t *tokenizer) pairs(value func(key, val string), block func(key string) error) error {
	for {
		kind, key, err := t.next()
		if err != nil {
			return t.wrapEOF(err)
		}
		switch kind {
		case tokClose:
			return nil
		case tokOpen:
			if err := t.skipBlock(); err != nil { // anonymous block: ignore
				return err
			}
			continue
		}
		kind, val, err := t.next()
		if err != nil {
			return t.wrapEOF(err)
		}
		switch kind {
		case tokClose: // a key without value ends the block
			return nil
		case tokOpen:
			if err := block(key); err != nil {
				return err
			}
		default:
			value(key, val)
		}
	}
}

func set(dst *string, v string) {
	if *dst == "" {
		*dst = strings.TrimSpace(v)
	}
}

func (t *tokenizer) parseGame() (DATGame, error) {
	var g DATGame
	err := t.pairs(func(key, val string) {
		switch key {
		case "name":
			set(&g.Name, val)
		case "description":
			set(&g.Description, val)
		case "comment":
			set(&g.Comment, val)
		case "region":
			set(&g.Region, val)
		case "serial":
			set(&g.Serial, val)
		case "releaseyear", "year":
			set(&g.ReleaseYear, val)
		case "developer":
			set(&g.Developer, val)
		case "publisher", "manufacturer":
			set(&g.Publisher, val)
		case "genre":
			set(&g.Genre, val)
		}
	}, func(key string) error {
		if key != "rom" && key != "disk" {
			return t.skipBlock()
		}
		rom, err := t.parseROM()
		if err != nil {
			return err
		}
		g.ROMs = append(g.ROMs, rom)
		return nil
	})
	return g, err
}

func (t *tokenizer) parseROM() (ROM, error) {
	var r ROM
	err := t.pairs(func(key, val string) {
		switch key {
		case "name":
			set(&r.Name, val)
		case "size":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				r.Size = n
			}
		case "crc":
			set(&r.CRC, strings.ToUpper(val))
		case "md5":
			set(&r.MD5, strings.ToUpper(val))
		case "sha1":
			set(&r.SHA1, strings.ToUpper(val))
		case "serial":
			set(&r.Serial, val)
		}
	}, func(string) error { return t.skipBlock() })
	return r, err
}
