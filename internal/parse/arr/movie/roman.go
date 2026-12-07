// Ported from Radarr (GPL-3.0): src/NzbDrone.Core/Parser/RomanNumerals/RomanNumeral.cs,
// RomanNumeralParser.cs, ArabicRomanNumeral.cs, commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.

package movie

import (
	"fmt"
	"strconv"
	"strings"
)

// RomanNumeral range.
const (
	RomanMinValue = 1
	RomanMaxValue = 3999
)

var (
	romanThousands = []string{"MMM", "MM", "M"}
	romanHundreds  = []string{"CM", "DCCC", "DCC", "DC", "D", "CD", "CCC", "CC", "C"}
	romanTens      = []string{"XC", "LXXX", "LXX", "LX", "L", "XL", "XXX", "XX", "X"}
	romanUnits     = []string{"IX", "VIII", "VII", "VI", "V", "IV", "III", "II", "I"}
)

// RomanNumeral is an integer shown as a Roman numeral.
type RomanNumeral int

// ParseRomanNumeral is the RomanNumeral(string) constructor: 0 when invalid.
func ParseRomanNumeral(s string) RomanNumeral {
	v, _ := TryParseRoman(s)
	return RomanNumeral(v)
}

// ToInt returns the value.
func (r RomanNumeral) ToInt() int { return int(r) }

// String returns the numeral, or an error text outside 1..3999 (C# throws).
func (r RomanNumeral) String() string {
	s, err := ToRoman(int(r))
	if err != nil {
		return err.Error()
	}
	return s
}

// ToRoman converts 1..3999 into a Roman numeral.
func ToRoman(number int) (string, error) {
	if number > RomanMaxValue {
		return "", fmt.Errorf("roman numerals can not be larger than %d", RomanMaxValue)
	}
	if number < RomanMinValue {
		return "", fmt.Errorf("roman numerals can not be smaller than %d", RomanMinValue)
	}
	thousands := number / 1000
	number %= 1000
	hundreds := number / 100
	number %= 100
	tens := number / 10
	units := number % 10
	var b strings.Builder
	if thousands > 0 {
		b.WriteString(romanThousands[3-thousands])
	}
	if hundreds > 0 {
		b.WriteString(romanHundreds[9-hundreds])
	}
	if tens > 0 {
		b.WriteString(romanTens[9-tens])
	}
	if units > 0 {
		b.WriteString(romanUnits[9-units])
	}
	return b.String(), nil
}

// TryParseRoman is RomanNumeral.TryParse (case-insensitive).
func TryParseRoman(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	text = strings.ToUpper(text)
	value := 0
	step := func(table []string, weight, top int) {
		for i, t := range table {
			if strings.HasPrefix(text, t) {
				value += weight * (top - i)
				text = text[len(t):]
				return
			}
		}
	}
	step(romanThousands, 1000, 3)
	step(romanHundreds, 100, 9)
	step(romanTens, 10, 9)
	step(romanUnits, 1, 9)
	if text != "" {
		return 0, false
	}
	return value, true
}

// ArabicRomanNumeral pairs a number with its Arabic and Roman spellings.
type ArabicRomanNumeral struct {
	ArabicNumeral         int
	ArabicNumeralAsString string
	RomanNumeral          string
}

// RomanNumeralLowerCase is the lower-case Roman spelling.
func (a ArabicRomanNumeral) RomanNumeralLowerCase() string { return strings.ToLower(a.RomanNumeral) }

// romanDefaultSize is RomanNumeralParser.DICTIONARY_PREPOPULATION_SIZE.
const romanDefaultSize = 20

// ArabicRomanNumeralsMapping is RomanNumeralParser.GetArabicRomanNumeralsMapping:
// the numbers 1..upTo (upTo <= 0 means the upstream default of 20) with their
// spellings.
func ArabicRomanNumeralsMapping(upTo int) []ArabicRomanNumeral {
	if upTo <= 0 {
		upTo = romanDefaultSize
	}
	out := make([]ArabicRomanNumeral, 0, upTo)
	for n := 1; n <= upTo && n <= RomanMaxValue; n++ {
		r, _ := ToRoman(n)
		out = append(out, ArabicRomanNumeral{n, strconv.Itoa(n), r})
	}
	return out
}

// ArabicRomanNumeralDictionary is RomanNumeralParser.GetArabicRomanNumeralAsDictionary.
func ArabicRomanNumeralDictionary(upTo int) map[int]string {
	out := map[int]string{}
	for _, a := range ArabicRomanNumeralsMapping(upTo) {
		out[a.ArabicNumeral] = a.RomanNumeral
	}
	return out
}
