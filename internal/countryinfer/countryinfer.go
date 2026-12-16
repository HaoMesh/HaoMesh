// Package countryinfer guesses an ISO-3166 alpha-2 country code from a node
// name. It is a fallback only: measured probe/inspection country always wins,
// and sources opt in explicitly.
package countryinfer

import "strings"

type rule struct {
	code  string
	terms []string
}

var rules = []rule{
	{"HK", []string{"香港", "hong kong", "hongkong", "hk", "🇭🇰"}},
	{"TW", []string{"台湾", "台灣", "taiwan", "tw", "🇹🇼"}},
	{"JP", []string{"日本", "japan", "jp", "东京", "tokyo", "大阪", "osaka", "🇯🇵"}},
	{"SG", []string{"新加坡", "singapore", "sg", "狮城", "🇸🇬"}},
	{"US", []string{"美国", "united states", "usa", "us", "洛杉矶", "los angeles", "硅谷", "seattle", "🇺🇸"}},
	{"KR", []string{"韩国", "韓國", "korea", "kr", "首尔", "seoul", "🇰🇷"}},
	{"GB", []string{"英国", "united kingdom", "uk", "gb", "london", "伦敦", "🇬🇧"}},
	{"DE", []string{"德国", "germany", "de", "法兰克福", "frankfurt", "🇩🇪"}},
	{"FR", []string{"法国", "france", "fr", "巴黎", "paris", "🇫🇷"}},
	{"NL", []string{"荷兰", "netherlands", "nl", "阿姆斯特丹", "amsterdam", "🇳🇱"}},
	{"CH", []string{"瑞士", "switzerland", "ch", "苏黎世", "zurich", "🇨🇭"}},
	{"CA", []string{"加拿大", "canada", "ca", "多伦多", "toronto", "🇨🇦"}},
	{"AU", []string{"澳大利亚", "澳洲", "australia", "au", "悉尼", "sydney", "🇦🇺"}},
	{"IN", []string{"印度", "india", "in", "孟买", "mumbai", "🇮🇳"}},
	{"TH", []string{"泰国", "thailand", "th", "曼谷", "bangkok", "🇹🇭"}},
	{"VN", []string{"越南", "vietnam", "vn", "🇻🇳"}},
	{"MY", []string{"马来西亚", "malaysia", "my", "吉隆坡", "kuala lumpur", "🇲🇾"}},
	{"TR", []string{"土耳其", "turkey", "tr", "伊斯坦布尔", "istanbul", "🇹🇷"}},
	{"RU", []string{"俄罗斯", "russia", "ru", "莫斯科", "moscow", "🇷🇺"}},
	{"BR", []string{"巴西", "brazil", "br", "圣保罗", "sao paulo", "🇧🇷"}},
	{"AR", []string{"阿根廷", "argentina", "ar", "🇦🇷"}},
	{"AE", []string{"阿联酋", "uae", "ae", "迪拜", "dubai", "🇦🇪"}},
	{"EU", []string{"欧洲", "europe", "eu", "🇪🇺"}},
}

// Infer returns the first matching country code or "".
func Infer(name string) string {
	lower := strings.ToLower(name)
	tokens := make(map[string]bool)
	for _, field := range strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '‍'
	}) {
		tokens[field] = true
	}
	for _, rule := range rules {
		for _, term := range rule.terms {
			if isCode(term) {
				if tokens[term] {
					return rule.code
				}
				continue
			}
			if strings.Contains(lower, term) {
				return rule.code
			}
		}
	}
	return ""
}

func isCode(term string) bool {
	if len(term) != 2 {
		return false
	}
	for _, r := range term {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}
