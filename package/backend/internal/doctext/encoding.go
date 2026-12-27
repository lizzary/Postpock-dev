package doctext

import (
	"bytes"
	"mime"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	utf "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

func decode(data []byte, isHTML bool) ([]byte, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\x00\x00\xfe\xff")), bytes.HasPrefix(data, []byte("\xff\xfe\x00\x00")):
		return utf32.UTF32(utf32.BigEndian, utf32.ExpectBOM).NewDecoder().Bytes(data)
	case bytes.HasPrefix(data, []byte("\xfe\xff")), bytes.HasPrefix(data, []byte("\xff\xfe")):
		return utf.UTF16(utf.BigEndian, utf.ExpectBOM).NewDecoder().Bytes(data)
	case bytes.HasPrefix(data, []byte("\xef\xbb\xbf")):
		return utf.UTF8BOM.NewDecoder().Bytes(data)
	case utf8.Valid(data):
		return data, nil
	}
	if isHTML {
		if enc := declaredEncoding(data); enc != nil {
			return enc.NewDecoder().Bytes(data)
		}
	}
	return guessEncoding(data).NewDecoder().Bytes(data)
}

// Without a declaration the HTML default would mask the CJK encodings.
func declaredEncoding(data []byte) encoding.Encoding {
	z := html.NewTokenizer(bytes.NewReader(data[:min(len(data), 1024)]))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := z.Token()
			if tag.Data != "meta" {
				continue
			}
			var label, pragma, content string
			for _, attr := range tag.Attr {
				switch attr.Key {
				case "charset":
					label = attr.Val
				case "http-equiv":
					pragma = attr.Val
				case "content":
					content = attr.Val
				}
			}
			if label == "" && strings.EqualFold(pragma, "content-type") {
				_, params, _ := mime.ParseMediaType(content)
				label = params["charset"]
			}
			if enc, _ := charset.Lookup(label); enc != nil {
				return enc
			}
		}
	}
}

func guessEncoding(data []byte) encoding.Encoding {
	// Skip ASCII preambles. Decode the sample with all four candidates, but
	// only allocate a full copy of a large document for the selected one.
	i := bytes.IndexFunc(data, func(r rune) bool { return r >= utf8.RuneSelf })
	sample := data[i:min(i+64<<10, len(data))]
	best, fewest, highest := japanese.ShiftJIS, len(sample)+1, 0
	for _, enc := range []encoding.Encoding{japanese.ShiftJIS, japanese.EUCJP, simplifiedchinese.GB18030, traditionalchinese.Big5} {
		decoded, err := enc.NewDecoder().Bytes(sample)
		if err != nil {
			continue
		}
		bad, score := languageScore(string(decoded))
		if bad < fewest || bad == fewest && score > highest {
			best, fewest, highest = enc, bad, score
		}
	}
	return best
}

// Many byte pairs are legal in several encodings. Prefer kana and frequent
// Han characters to runs of half-width kana, symbols or uncommon ideographs.
func languageScore(text string) (bad, score int) {
	const common = "的一是在不了有和人这這中大为為上个個我以要他时時来來用们們生到作地于於出就分对對成会會可主发發年动動同工也能下过過子说說产產种種面而方后後多定行学學法所民得经經之进進部度家如水化高自二理起小物现实實加都两兩体體制机機当當使点點从從业業本去好你日月文字語语言简簡繁汉漢图圖书書新読見世界测试測試、。！？「」"
	for _, r := range text {
		switch {
		case r == utf8.RuneError:
			bad++
		case r < utf8.RuneSelf:
		case strings.ContainsRune(common, r):
			score += 5
		case r >= 0xff61 && r <= 0xff9f:
			score--
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			score += 4
		case unicode.Is(unicode.Han, r):
			score++
		default:
			score--
		}
	}
	return bad, score
}
