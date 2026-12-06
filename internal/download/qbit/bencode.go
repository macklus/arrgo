package qbit

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strconv"
)

// InfoHash returns the v1 info-hash (hex sha1 of the bencoded info dictionary) of a .torrent.
func InfoHash(torrent []byte) (string, error) {
	if len(torrent) == 0 || torrent[0] != 'd' {
		return "", errors.New("not a torrent file")
	}
	i := 1
	for i < len(torrent) && torrent[i] != 'e' {
		key, next, err := bstring(torrent, i)
		if err != nil {
			return "", err
		}
		end, err := skip(torrent, next)
		if err != nil {
			return "", err
		}
		if key == "info" {
			h := sha1.Sum(torrent[next:end])
			return hex.EncodeToString(h[:]), nil
		}
		i = end
	}
	return "", errors.New("torrent without info dictionary")
}

func bstring(b []byte, i int) (string, int, error) {
	j := i
	for j < len(b) && b[j] != ':' {
		j++
	}
	n, err := strconv.Atoi(string(b[i:j]))
	if err != nil || j+1+n > len(b) {
		return "", 0, errors.New("bad bencode string")
	}
	return string(b[j+1 : j+1+n]), j + 1 + n, nil
}

// skip returns the index after the bencoded value starting at i.
func skip(b []byte, i int) (int, error) {
	if i >= len(b) {
		return 0, errors.New("truncated bencode")
	}
	switch c := b[i]; {
	case c == 'i':
		for j := i + 1; j < len(b); j++ {
			if b[j] == 'e' {
				return j + 1, nil
			}
		}
		return 0, errors.New("bad bencode int")
	case c == 'l' || c == 'd':
		j := i + 1
		for j < len(b) && b[j] != 'e' {
			var err error
			if j, err = skip(b, j); err != nil {
				return 0, err
			}
		}
		if j >= len(b) {
			return 0, errors.New("truncated bencode container")
		}
		return j + 1, nil
	case c >= '0' && c <= '9':
		_, next, err := bstring(b, i)
		return next, err
	}
	return 0, errors.New("bad bencode value")
}
