package content

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func Normalize(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFKC.String(text))), " ")
}

var digits = regexp.MustCompile(`[0-9]+`)

// 先按有效位数，再按数值排，标题中的长数字也不必转换成机器整数。
func TitleKey(title string) string {
	return digits.ReplaceAllStringFunc(Normalize(title), func(number string) string {
		significant := strings.TrimLeft(number, "0")
		return fmt.Sprintf("%08d%s", len(significant), significant)
	})
}

func Language(text string) string {
	var han, latin int
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return "ja"
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	if han > 0 && han*2 >= latin {
		return "zh"
	}
	return "en"
}
