package doctext

import (
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	utf "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

func encoded(t *testing.T, enc encoding.Encoding, s string) []byte {
	t.Helper()
	data, err := enc.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecode(t *testing.T) {
	for _, tc := range []struct {
		enc  encoding.Encoding
		text string
		html bool
	}{
		{utf.UTF8BOM, "文章と写真", false},
		{utf.UTF16(utf.LittleEndian, utf.UseBOM), "繁體字與日本語", false},
		{utf32.UTF32(utf32.BigEndian, utf32.UseBOM), "日本語の見出し", false},
		{utf.UTF8, "<meta charset=Shift_JIS><p>文字が読める</p>", true},
		{charmap.Windows1252, "<meta charset=windows-1252><p>café</p>", true},
		{japanese.ShiftJIS, "<p>charset についての説明</p>", true},
		{japanese.ShiftJIS, "<meta http-equiv='content-type' content='text/html; charset=shift_jis'><p>日本語</p>", true},
		{japanese.ShiftJIS, "日本語テキスト", false},
		{japanese.ShiftJIS, "これは日本語のテストです。", false},
		{japanese.ShiftJIS, "こんにちは世界！", false},
		{japanese.EUCJP, "こんにちは。明日は楽しい一日です。", false},
		{japanese.EUCJP, "日本語のテキストです。", false},
		{simplifiedchinese.GB18030, "你好，世界！", false},
		{traditionalchinese.Big5, "中文", false},
		{simplifiedchinese.GB18030, "一篇简体中文文章，和大家分享。", false},
		{traditionalchinese.Big5, "繁體中文測試，謝謝大家！", false},
	} {
		data := encoded(t, tc.enc, tc.text)
		got, err := decode(data, tc.html)
		if err != nil || string(got) != tc.text {
			t.Errorf("%v: %q decoded as %q (%v)", tc.enc, tc.text, got, err)
		}
	}
}
