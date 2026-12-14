package smartops

import (
	"strings"
	"unicode"

	"github.com/MoeForge/moego/regexp"
)

// Twelve stars guarantee both flavors. Nine rounds guarantee a non-watermelon.
// Accept one final answer, never arbitrary text containing the expected digits.
var candyFinal = regexp.MustCompile(`^(?:(?:最终)?(?:答案|结果)(?:为|是)?[:：]?|(?:最少|至少)(?:需要)?(?:取出|抽取|摸出)?|(?:需要|取出|抽取|摸出))?(?:21|二十一)(?:个|颗|粒)?(?:糖果|糖)?(?:即可)?[。.!！]?$|^(?:(?:the)?answer(?:is|:)?|atleast)?21(?:candies)?[.!]?$`)
var splitDigits = regexp.MustCompile(`[0-9０-９][\s\p{Zs}*_]+[0-9０-９]`)

func candyCorrect(text string) bool {
	if splitDigits.MatchString(text) {
		return false
	}
	answer := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || strings.ContainsRune("*_`\"'“”", r):
			return -1
		case r >= '０' && r <= '９':
			return r - '０' + '0'
		default:
			return unicode.ToLower(r)
		}
	}, text)
	return candyFinal.MatchString(answer)
}
