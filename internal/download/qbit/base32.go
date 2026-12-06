package qbit

import "encoding/base32"

func base32Decode(s string) ([]byte, error) { return base32.StdEncoding.DecodeString(s) }
