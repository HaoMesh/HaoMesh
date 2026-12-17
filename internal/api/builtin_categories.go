package api

import "haomesh/internal/model"

// categoryRule is one entry of the built-in classification catalogue.
//
// Rules are declared as data so the whole catalogue stays reviewable: the
// matcher, the target policy group and the priority all read from one line.
type categoryRule struct {
	name     string
	priority int
	match    model.RouteMatch
	group    string
	disabled bool // shipped but off by default: regional or niche services
}

// categorySection groups rules that share a policy group and a priority band.
type categorySection struct {
	group    string
	label    string
	source   string
	base     int
	rules    []categoryRule
	disabled bool
}

const (
	categorySourceMetaCubeX    = "MetaCubeX/meta-rules-dat"
	categorySourceBlackmatrix7 = "blackmatrix7/ios_rule_script"
	categorySourceLoyalsoldier = "Loyalsoldier/clash-rules"
	categorySourceAdRules      = "privacy-protection/anti-AD"
	categorySourceHaoMesh      = "HaoMesh Standard"
	categoryURLMetaCubeX       = "https://github.com/MetaCubeX/meta-rules-dat"
	categoryURLBlackmatrix7    = "https://github.com/blackmatrix7/ios_rule_script"
	categoryURLLoyalsoldier    = "https://github.com/Loyalsoldier/clash-rules"
	categoryURLAdRules         = "https://github.com/privacy-protection/anti-AD"
	categoryURLHaoMesh         = ""
)

// builtinCategoryRules returns the full built-in classification catalogue.
//
// Priority bands are deliberate: lower numbers win. Blocking sits at the top so
// an ad or tracker domain can never be reached through a more specific rule,
// then AI and account-sensitive services, then media, then everything that
// should simply reach the internet, and finally domestic traffic and private
// networks which must stay direct.
func builtinCategoryRules() []model.CreateRouteRuleInput {
	enabled := true
	out := make([]model.CreateRouteRuleInput, 0, 320)

	for _, section := range builtinCategorySections() {
		priority := section.base
		for _, rule := range section.rules {
			disabled := rule.disabled || section.disabled
			group := rule.group
			if group == "" {
				group = section.group
			}
			out = append(out, model.CreateRouteRuleInput{
				Name:          rule.name,
				Priority:      intPtr(priority),
				Match:         rule.match,
				TargetType:    model.RouteTargetGroup,
				TargetGroup:   group,
				MinTrustClass: "T4",
				Enabled:       boolPtr(!disabled),
				SourceLabel:   section.source,
				SourceURL:     section.url(),
			})
			priority++
		}
	}
	_ = enabled
	return out
}

func (s categorySection) url() string {
	switch s.source {
	case categorySourceMetaCubeX:
		return categoryURLMetaCubeX
	case categorySourceBlackmatrix7:
		return categoryURLBlackmatrix7
	case categorySourceLoyalsoldier:
		return categoryURLLoyalsoldier
	case categorySourceAdRules:
		return categoryURLAdRules
	default:
		return categoryURLHaoMesh
	}
}

// geositeRule and suffixRule keep the catalogue dense and uniform.
func geositeRule(name string, value string) categoryRule {
	return categoryRule{name: name, match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: value}}
}

func suffixRule(name string, value string) categoryRule {
	return categoryRule{name: name, match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: value}}
}

func geoipRule(name string, value string) categoryRule {
	return categoryRule{name: name, match: model.RouteMatch{Type: model.RouteMatchGeoIP, Value: value}}
}

func cidrRule(name string, value string) categoryRule {
	return categoryRule{name: name, match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: value}}
}

func off(r categoryRule) categoryRule {
	r.disabled = true
	return r
}

func builtinCategorySections() []categorySection {
	return []categorySection{
		// ── 0-19 私有网络：必须直连 ──────────────────────────────────
		{
			group: "国内直连", source: categorySourceHaoMesh, base: 5,
			rules: []categoryRule{
				cidrRule("本地回环 (127.0.0.0/8)", "127.0.0.0/8"),
				cidrRule("内网组网 (100.64.0.0/10)", "100.64.0.0/10"),
				cidrRule("局域网 (10.0.0.0/8)", "10.0.0.0/8"),
				cidrRule("局域网 (172.16.0.0/12)", "172.16.0.0/12"),
				cidrRule("局域网 (192.168.0.0/16)", "192.168.0.0/16"),
				cidrRule("链路本地 (169.254.0.0/16)", "169.254.0.0/16"),
				geositeRule("私有域名 (private)", "private"),
			},
		},
		// ── 20-29 广告与追踪拦截 ────────────────────────────────────
		{
			group: "广告拦截", source: categorySourceAdRules, base: 20,
			rules: []categoryRule{
				geositeRule("全量广告与追踪 (category-ads-all)", "category-ads-all"),
				geositeRule("广告域名 (category-ads)", "category-ads"),
				suffixRule("Google 广告 (doubleclick)", "doubleclick.net"),
				suffixRule("Google 广告 (googlesyndication)", "googlesyndication.com"),
				suffixRule("Google 广告 (googleadservices)", "googleadservices.com"),
				suffixRule("Google 分析 (google-analytics)", "google-analytics.com"),
				suffixRule("Google 标签管理 (googletagmanager)", "googletagmanager.com"),
				suffixRule("Google 标签服务 (googletagservices)", "googletagservices.com"),
				suffixRule("Facebook 像素 (connect.facebook)", "connect.facebook.net"),
				suffixRule("Facebook 广告 (an.facebook)", "an.facebook.com"),
				suffixRule("亚马逊广告 (amazon-adsystem)", "amazon-adsystem.com"),
				suffixRule("亚马逊联盟 (assoc-amazon)", "assoc-amazon.com"),
				suffixRule("Criteo 重定向广告", "criteo.com"),
				suffixRule("Criteo 广告网络", "criteo.net"),
				suffixRule("Taboola 内容推荐", "taboola.com"),
				suffixRule("Outbrain 内容推荐", "outbrain.com"),
				suffixRule("AppNexus 广告交易", "adnxs.com"),
				suffixRule("Rubicon 广告交易", "rubiconproject.com"),
				suffixRule("PubMatic 广告交易", "pubmatic.com"),
				suffixRule("OpenX 广告交易", "openx.net"),
				suffixRule("SmartAdServer 广告", "smartadserver.com"),
				suffixRule("Casale Media 广告", "casalemedia.com"),
				suffixRule("Scorecard 广告研究", "scorecardresearch.com"),
				suffixRule("Quantcast 广告", "quantserve.com"),
				suffixRule("Adobe 追踪 (omtrdc)", "omtrdc.net"),
				suffixRule("Adobe 追踪 (demdex)", "demdex.net"),
				suffixRule("Adobe 追踪 (2o7)", "2o7.net"),
				suffixRule("Oracle 追踪 (bluekai)", "bluekai.com"),
				suffixRule("Lotame 数据", "crwdcntrl.net"),
				suffixRule("Nielsen 测量", "imrworldwide.com"),
				suffixRule("Comscore 测量", "comscore.com"),
				suffixRule("Adjust 归因", "adjust.com"),
				suffixRule("AppsFlyer 归因", "appsflyer.com"),
				suffixRule("Branch 归因", "branch.io"),
				suffixRule("Kochava 归因", "kochava.com"),
				suffixRule("Bugly 崩溃上报", "bugly.qq.com"),
				suffixRule("友盟统计 (umeng)", "umeng.com"),
				suffixRule("友盟统计 (umengcloud)", "umengcloud.com"),
				suffixRule("极光推送 (jiguang)", "jiguang.cn"),
				suffixRule("百度统计 (hm.baidu)", "hm.baidu.com"),
				suffixRule("腾讯分析 (pingfore)", "pingfore.qq.com"),
				suffixRule("AdColony 广告 SDK", "adcolony.com"),
				suffixRule("Unity 广告", "unityads.unity3d.com"),
				suffixRule("Vungle 广告", "vungle.com"),
				suffixRule("Chartboost 广告", "chartboost.com"),
				suffixRule("AppLovin 广告", "applovin.com"),
				suffixRule("IronSource 广告", "ironsrc.com"),
				suffixRule("MoPub 广告", "mopub.com"),
				suffixRule("InMobi 广告", "inmobi.com"),
				suffixRule("Smaato 广告", "smaato.net"),
				suffixRule("StartApp 广告", "startappservice.com"),
				suffixRule("Mintegral 广告", "mintegral.com"),
				suffixRule("Pangle / 穿山甲广告", "pangolin-sdk-toutiao.com"),
				suffixRule("字节广告 (byteoversea)", "byteoversea.com"),
			},
		},
		// ── 30-39 AI 服务 ───────────────────────────────────────────
		{
			group: "ChatGPT / OpenAI", source: categorySourceMetaCubeX, base: 30,
			rules: []categoryRule{
				suffixRule("OpenAI 主域", "openai.com"),
				suffixRule("ChatGPT", "chatgpt.com"),
				suffixRule("OpenAI 静态资源 (oaistatic)", "oaistatic.com"),
				suffixRule("OpenAI 用户内容 (oaiusercontent)", "oaiusercontent.com"),
				suffixRule("OpenAI 认证 (auth0)", "auth0.openai.com"),
				suffixRule("Sora 视频", "sora.com"),
				off(suffixRule("OpenAI Azure 终结点", "openai.azure.com")),
			},
		},
		{
			group: "Claude", source: categorySourceMetaCubeX, base: 33,
			rules: []categoryRule{
				suffixRule("Claude 主域", "claude.ai"),
				suffixRule("Anthropic API", "anthropic.com"),
				suffixRule("Claude 用户内容", "claudeusercontent.com"),
				suffixRule("Claude 短链 (clau.de)", "clau.de"),
			},
		},
		{
			group: "Gemini", source: categorySourceBlackmatrix7, base: 36,
			rules: []categoryRule{
				suffixRule("Gemini 应用", "gemini.google.com"),
				suffixRule("Google AI Studio", "aistudio.google.com"),
				suffixRule("Gemini API (generativelanguage)", "generativelanguage.googleapis.com"),
				suffixRule("Google AI 开发者", "ai.google.dev"),
				suffixRule("Google Vertex AI", "aiplatform.googleapis.com"),
				suffixRule("Bard / Gemini 域名", "bard.google.com"),
			},
		},
		{
			group: "Grok / xAI", source: categorySourceBlackmatrix7, base: 40,
			rules: []categoryRule{
				suffixRule("Grok 应用", "grok.com"),
				suffixRule("xAI 主域", "x.ai"),
				suffixRule("xAI API", "api.x.ai"),
			},
		},
		{
			group: "AI 服务", source: categorySourceBlackmatrix7, base: 43,
			rules: []categoryRule{
				suffixRule("Perplexity", "perplexity.ai"),
				suffixRule("GitHub Copilot", "githubcopilot.com"),
				suffixRule("Cursor IDE", "cursor.com"),
				suffixRule("Cursor 遥测", "cursor.sh"),
				suffixRule("Hugging Face", "huggingface.co"),
				suffixRule("Hugging Face CDN", "hf.co"),
				suffixRule("Mistral AI", "mistral.ai"),
				suffixRule("Cohere AI", "cohere.com"),
				suffixRule("Together AI", "together.ai"),
				suffixRule("Groq Cloud", "groq.com"),
				suffixRule("Replicate", "replicate.com"),
				suffixRule("OpenRouter", "openrouter.ai"),
				suffixRule("Poe", "poe.com"),
				suffixRule("You.com", "you.com"),
				suffixRule("Character.AI", "character.ai"),
				suffixRule("Pi AI", "pi.ai"),
				suffixRule("DeepSeek", "deepseek.com"),
				suffixRule("Moonshot / Kimi", "moonshot.cn"),
				suffixRule("Zhipu / 智谱", "bigmodel.cn"),
				suffixRule("通义千问", "dashscope.aliyuncs.com"),
				off(suffixRule("Midjourney", "midjourney.com")),
				off(suffixRule("Stability AI", "stability.ai")),
				off(suffixRule("Runway 视频", "runwayml.com")),
				off(suffixRule("ElevenLabs 语音", "elevenlabs.io")),
				off(suffixRule("Suno 音乐", "suno.com")),
				off(suffixRule("Udio 音乐", "udio.com")),
				off(suffixRule("Luma 视频", "lumalabs.ai")),
				off(suffixRule("Kling 可灵", "klingai.com")),
			},
		},
		// ── 50-59 流媒体 ────────────────────────────────────────────
		{
			group: "流媒体", source: categorySourceMetaCubeX, base: 50,
			rules: []categoryRule{
				geositeRule("YouTube", "youtube"),
				geositeRule("Netflix", "netflix"),
				geositeRule("Disney+", "disney"),
				geositeRule("HBO Max", "hbo"),
				geositeRule("Prime Video", "amazon"),
				geositeRule("Hulu", "hulu"),
				geositeRule("Spotify", "spotify"),
				geositeRule("TikTok 国际版", "tiktok"),
				geositeRule("Twitch", "twitch"),
				geositeRule("Apple TV", "apple-tvplus"),
				suffixRule("Apple Music", "music.apple.com"),
				suffixRule("Paramount+", "paramountplus.com"),
				suffixRule("Peacock", "peacocktv.com"),
				suffixRule("Crunchyroll 动画", "crunchyroll.com"),
				suffixRule("Bilibili 国际版", "bilibili.tv"),
				suffixRule("Vimeo", "vimeo.com"),
				suffixRule("Dailymotion", "dailymotion.com"),
				suffixRule("SoundCloud", "soundcloud.com"),
				suffixRule("Tidal 音乐", "tidal.com"),
				suffixRule("Deezer 音乐", "deezer.com"),
				suffixRule("QQ 音乐", "y.qq.com"),
				suffixRule("网易云音乐", "music.163.com"),
				suffixRule("爱奇艺", "iqiyi.com"),
				suffixRule("腾讯视频", "v.qq.com"),
				suffixRule("优酷", "youku.com"),
				suffixRule("芒果 TV", "mgtv.com"),
				off(suffixRule("Bahamut 动画疯", "bahamut.com.tw")),
				off(suffixRule("Abema TV", "abema.tv")),
				off(suffixRule("Niconico", "nicovideo.jp")),
				off(suffixRule("DAZN 体育", "dazn.com")),
				off(suffixRule("Sky Go", "skygo.sky.com")),
			},
		},
		// ── 60-69 社交与即时通讯 ────────────────────────────────────
		{
			group: "电报消息", source: categorySourceLoyalsoldier, base: 60,
			rules: []categoryRule{
				geositeRule("Telegram", "telegram"),
				suffixRule("X (Twitter)", "x.com"),
				suffixRule("Twitter", "twitter.com"),
				suffixRule("Twimg CDN", "twimg.com"),
				suffixRule("Discord", "discord.com"),
				suffixRule("Discord CDN", "discordapp.com"),
				suffixRule("WhatsApp", "whatsapp.com"),
				suffixRule("WhatsApp 网络", "whatsapp.net"),
				suffixRule("Signal", "signal.org"),
				suffixRule("Line", "line.me"),
				suffixRule("Facebook", "facebook.com"),
				suffixRule("Facebook CDN", "fbcdn.net"),
				suffixRule("Instagram", "instagram.com"),
				suffixRule("Messenger", "messenger.com"),
				suffixRule("Reddit", "reddit.com"),
				suffixRule("Reddit 媒体", "redd.it"),
				suffixRule("Reddit 图片", "redditmedia.com"),
				suffixRule("Pinterest", "pinterest.com"),
				suffixRule("Tumblr", "tumblr.com"),
				suffixRule("LinkedIn", "linkedin.com"),
				suffixRule("Mastodon 社交", "mastodon.social"),
				suffixRule("Bluesky", "bsky.app"),
				suffixRule("Threads", "threads.net"),
				suffixRule("Snapchat", "snapchat.com"),
				suffixRule("VKontakte", "vk.com"),
				suffixRule("Slack", "slack.com"),
				suffixRule("Zoom", "zoom.us"),
				suffixRule("Microsoft Teams", "teams.microsoft.com"),
			},
		},
		// ── 70-79 开发与云服务 ──────────────────────────────────────
		{
			group: "GitHub 与开发", source: categorySourceMetaCubeX, base: 70,
			rules: []categoryRule{
				geositeRule("GitHub", "github"),
				suffixRule("GitHub CDN", "githubusercontent.com"),
				suffixRule("GitHub 静态资源", "githubassets.com"),
				suffixRule("GitHub 包管理", "ghcr.io"),
				suffixRule("GitLab", "gitlab.com"),
				suffixRule("Bitbucket", "bitbucket.org"),
				suffixRule("Docker Hub", "docker.com"),
				suffixRule("Docker Registry", "docker.io"),
				suffixRule("npm Registry", "npmjs.org"),
				suffixRule("npm Registry", "npmjs.com"),
				suffixRule("PyPI", "pypi.org"),
				suffixRule("PyPI 文件", "pythonhosted.org"),
				suffixRule("RubyGems", "rubygems.org"),
				suffixRule("Crates.io", "crates.io"),
				suffixRule("Maven Central", "maven.org"),
				suffixRule("NuGet", "nuget.org"),
				suffixRule("Go Modules", "proxy.golang.org"),
				suffixRule("Cloudflare", "cloudflare.com"),
				suffixRule("Cloudflare Workers", "workers.dev"),
				suffixRule("Cloudflare 页面", "pages.dev"),
				suffixRule("Vercel", "vercel.com"),
				suffixRule("Vercel 应用", "vercel.app"),
				suffixRule("Netlify", "netlify.app"),
				suffixRule("Netlify 主域", "netlify.com"),
				suffixRule("Render", "render.com"),
				suffixRule("Railway", "railway.app"),
				suffixRule("Fly.io", "fly.io"),
				suffixRule("Supabase", "supabase.co"),
				suffixRule("Supabase 主域", "supabase.com"),
				suffixRule("Firebase", "firebaseio.com"),
				suffixRule("Firebase 主域", "firebase.google.com"),
				suffixRule("AWS", "amazonaws.com"),
				suffixRule("Google Cloud", "googleapis.com"),
				suffixRule("Azure", "azure.com"),
				suffixRule("Azure CDN", "azureedge.net"),
				suffixRule("Stack Overflow", "stackoverflow.com"),
				suffixRule("Stack Exchange", "stackexchange.com"),
				suffixRule("MDN", "developer.mozilla.org"),
				suffixRule("Notion", "notion.so"),
				suffixRule("Notion 静态资源", "notion.site"),
				suffixRule("Figma", "figma.com"),
				suffixRule("JetBrains", "jetbrains.com"),
				suffixRule("VS Code 市场", "visualstudio.com"),
				suffixRule("Postman", "postman.com"),
				suffixRule("Sentry", "sentry.io"),
				suffixRule("Datadog", "datadoghq.com"),
				suffixRule("Grafana", "grafana.com"),
				off(suffixRule("CircleCI", "circleci.com")),
				off(suffixRule("Travis CI", "travis-ci.com")),
			},
		},
		// ── 80-89 金融与支付 ────────────────────────────────────────
		{
			group: "金融与支付", source: categorySourceLoyalsoldier, base: 80,
			rules: []categoryRule{
				suffixRule("PayPal", "paypal.com"),
				suffixRule("PayPal 静态资源", "paypalobjects.com"),
				suffixRule("Stripe", "stripe.com"),
				suffixRule("Stripe 支付", "stripe.network"),
				suffixRule("Coinbase", "coinbase.com"),
				suffixRule("Binance", "binance.com"),
				suffixRule("Kraken", "kraken.com"),
				suffixRule("OKX", "okx.com"),
				suffixRule("Bybit", "bybit.com"),
				suffixRule("Wise 汇款", "wise.com"),
				suffixRule("Revolut", "revolut.com"),
				suffixRule("Monzo", "monzo.com"),
				suffixRule("Chase 银行", "chase.com"),
				suffixRule("Bank of America", "bankofamerica.com"),
				suffixRule("Wells Fargo", "wellsfargo.com"),
				suffixRule("Citi 花旗", "citibank.com"),
				suffixRule("HSBC 汇丰", "hsbc.com"),
				suffixRule("American Express", "americanexpress.com"),
				suffixRule("Visa", "visa.com"),
				suffixRule("Mastercard", "mastercard.com"),
				suffixRule("Plaid 银行连接", "plaid.com"),
				off(suffixRule("Robinhood 券商", "robinhood.com")),
				off(suffixRule("Interactive Brokers", "interactivebrokers.com")),
				off(suffixRule("Schwab 券商", "schwab.com")),
			},
		},
		// ── 90-99 游戏 ──────────────────────────────────────────────
		{
			group: "游戏低延迟", source: categorySourceBlackmatrix7, base: 90,
			rules: []categoryRule{
				geositeRule("Steam", "steam"),
				suffixRule("Steam 商店", "steampowered.com"),
				suffixRule("Steam 社区", "steamcommunity.com"),
				suffixRule("Epic Games", "epicgames.com"),
				suffixRule("Epic CDN", "epicgames.dev"),
				suffixRule("Riot Games", "riotgames.com"),
				suffixRule("League of Legends", "leagueoflegends.com"),
				suffixRule("Valorant", "playvalorant.com"),
				suffixRule("Battle.net", "battle.net"),
				suffixRule("Blizzard", "blizzard.com"),
				suffixRule("EA", "ea.com"),
				suffixRule("Ubisoft", "ubisoft.com"),
				suffixRule("Xbox Live", "xboxlive.com"),
				suffixRule("PlayStation Network", "playstation.net"),
				suffixRule("Nintendo", "nintendo.com"),
				suffixRule("GOG", "gog.com"),
				suffixRule("Minecraft", "minecraft.net"),
				suffixRule("Roblox", "roblox.com"),
				suffixRule("Supercell", "supercell.com"),
				off(suffixRule("Genshin 原神国际服", "genshin.hoyoverse.com")),
				off(suffixRule("HoYoverse", "hoyoverse.com")),
				off(suffixRule("Final Fantasy XIV", "finalfantasyxiv.com")),
			},
		},
		// ── 100-109 购物与生活 ──────────────────────────────────────
		{
			group: "海外购物", source: categorySourceHaoMesh, base: 100,
			rules: []categoryRule{
				suffixRule("Amazon", "amazon.com"),
				suffixRule("Amazon 静态资源", "media-amazon.com"),
				suffixRule("eBay", "ebay.com"),
				suffixRule("AliExpress 国际站", "aliexpress.com"),
				suffixRule("Temu", "temu.com"),
				suffixRule("Shein", "shein.com"),
				suffixRule("Etsy", "etsy.com"),
				suffixRule("Walmart", "walmart.com"),
				suffixRule("Best Buy", "bestbuy.com"),
				suffixRule("Target", "target.com"),
				suffixRule("IKEA", "ikea.com"),
				suffixRule("Nike", "nike.com"),
				suffixRule("Adidas", "adidas.com"),
				suffixRule("Booking 酒店", "booking.com"),
				suffixRule("Airbnb", "airbnb.com"),
				suffixRule("Agoda", "agoda.com"),
				suffixRule("Expedia", "expedia.com"),
				suffixRule("Uber", "uber.com"),
				suffixRule("DoorDash", "doordash.com"),
				off(suffixRule("StockX 球鞋", "stockx.com")),
				off(suffixRule("Farfetch 奢侈品", "farfetch.com")),
			},
		},
		// ── 110-119 Apple 与生态 ────────────────────────────────────
		{
			group: "Apple 服务", source: categorySourceLoyalsoldier, base: 110,
			rules: []categoryRule{
				geositeRule("Apple 中国区 (apple-cn)", "apple-cn"),
				suffixRule("Apple ID", "appleid.apple.com"),
				suffixRule("iCloud", "icloud.com"),
				suffixRule("App Store", "apps.apple.com"),
				suffixRule("Apple 推送", "push.apple.com"),
				suffixRule("Apple 更新", "swcdn.apple.com"),
				suffixRule("Apple 开发者", "developer.apple.com"),
				suffixRule("TestFlight", "testflight.apple.com"),
			},
		},
		// ── 120-129 新闻、百科与工具 ────────────────────────────────
		{
			group: "国际资讯", source: categorySourceHaoMesh, base: 120,
			rules: []categoryRule{
				suffixRule("Wikipedia", "wikipedia.org"),
				suffixRule("Wikimedia", "wikimedia.org"),
				suffixRule("Wiktionary", "wiktionary.org"),
				suffixRule("BBC", "bbc.com"),
				suffixRule("BBC 静态资源", "bbci.co.uk"),
				suffixRule("CNN", "cnn.com"),
				suffixRule("The New York Times", "nytimes.com"),
				suffixRule("The Guardian", "theguardian.com"),
				suffixRule("Reuters", "reuters.com"),
				suffixRule("Bloomberg", "bloomberg.com"),
				suffixRule("Wall Street Journal", "wsj.com"),
				suffixRule("The Economist", "economist.com"),
				suffixRule("Medium", "medium.com"),
				suffixRule("Substack", "substack.com"),
				suffixRule("Quora", "quora.com"),
				suffixRule("Yahoo", "yahoo.com"),
				suffixRule("Bing", "bing.com"),
				suffixRule("DuckDuckGo", "duckduckgo.com"),
				suffixRule("Speedtest", "speedtest.net"),
				suffixRule("Internet Archive", "archive.org"),
				suffixRule("Wayback Machine", "web.archive.org"),
				off(suffixRule("Patreon", "patreon.com")),
				off(suffixRule("OnlyFans", "onlyfans.com")),
			},
		},
		// ── 130-139 邮件与生产力 ────────────────────────────────────
		{
			group: "国际资讯", source: categorySourceHaoMesh, base: 130,
			rules: []categoryRule{
				suffixRule("Gmail", "gmail.com"),
				suffixRule("Google Workspace", "google.com"),
				suffixRule("Outlook", "outlook.com"),
				suffixRule("Proton Mail", "proton.me"),
				suffixRule("Proton Mail 旧域", "protonmail.com"),
				suffixRule("Zoho Mail", "zoho.com"),
				suffixRule("Dropbox", "dropbox.com"),
				suffixRule("Dropbox 静态资源", "dropboxusercontent.com"),
				suffixRule("Google Drive", "drive.google.com"),
				suffixRule("OneDrive", "onedrive.com"),
				suffixRule("Box 存储", "box.com"),
				suffixRule("Trello", "trello.com"),
				suffixRule("Asana", "asana.com"),
				suffixRule("Airtable", "airtable.com"),
				suffixRule("Miro", "miro.com"),
				suffixRule("Calendly", "calendly.com"),
			},
		},
		// ── 150-159 国内直连 ────────────────────────────────────────
		{
			group: "国内直连", source: categorySourceMetaCubeX, base: 150,
			rules: []categoryRule{
				geositeRule("中国大陆域名 (cn)", "cn"),
				geoipRule("中国大陆 IP (CN)", "CN"),
				geositeRule("中国大陆媒体 (cn-media)", "cn-media"),
				geositeRule("腾讯 (tencent)", "tencent"),
				geositeRule("阿里巴巴 (alibaba)", "alibaba"),
				geositeRule("百度 (baidu)", "baidu"),
				geositeRule("字节跳动 (bytedance)", "bytedance"),
				geositeRule("网易 (netease)", "netease"),
				geositeRule("京东 (jd)", "jd"),
				geositeRule("小米 (xiaomi)", "xiaomi"),
				geositeRule("华为 (huawei)", "huawei"),
				geositeRule("新浪微博 (weibo)", "weibo"),
				geositeRule("知乎 (zhihu)", "zhihu"),
				geositeRule("哔哩哔哩 (bilibili)", "bilibili"),
				geositeRule("美团 (meituan)", "meituan"),
				geositeRule("携程 (ctrip)", "ctrip"),
				geositeRule("滴滴 (didiglobal)", "didiglobal"),
				geositeRule("中国银行 (bank)", "bank"),
				geositeRule("中国教育网 (edu)", "edu"),
				geositeRule("政府网站 (gov)", "gov"),
			},
		},
		// ── 160-169 Microsoft 与办公 ────────────────────────────────
		{
			group: "国内直连", source: categorySourceLoyalsoldier, base: 160,
			rules: []categoryRule{
				geositeRule("Microsoft (microsoft)", "microsoft"),
				suffixRule("Office 365", "office.com"),
				suffixRule("Office 365 静态资源", "office.net"),
				suffixRule("Microsoft 登录", "login.microsoftonline.com"),
				suffixRule("Windows Update", "windowsupdate.com"),
				suffixRule("Skype", "skype.com"),
			},
		},
	}
}
