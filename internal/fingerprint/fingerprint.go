// Package fingerprint — Build25 浏览器指纹。
//
// 对齐 2026-06 chatgpt.com sentinel SDK 抓包: 25 元素 fingerprint config,
// 用于 /chat-requirements/prepare、/sentinel/req 和 PoW proof token。
//
// 所有指纹数据池统一来自 internal/browserfp,本包只做 Build25 算法。
package fingerprint

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"aurora/internal/browserfp"
)

// Options 浏览器指纹模拟选项。所有字段由调用方从 browserfp 传入。
type Options struct {
	UserAgent           string
	Languages           []string
	Platform            string
	ScreenWidth         int
	ScreenHeight        int
	HardwareConcurrency int
	Timezone            string
	PageOpenedSeconds   float64
	BuildID             string
	RandomDocKey        string
	RandomWindowKey     string
	JSHeapSizeLimit     int64
	// PerfNowMs 直接指定 performance.now() (毫秒);>0 时优先于 PageOpenedSeconds。
	PerfNowMs float64
	// DeviceID 写入 [14];为空时每次生成新的 UUID (对齐 SDK 的 a.a())。
	DeviceID string
	// ScriptURL 写入 [5];为空时从 browserfp.ScriptURLs 随机挑。
	ScriptURL string
	// NilScriptURL 为 true 时 [5] 输出 null (浏览器 document.scripts 为空)。
	NilScriptURL bool
	// NavigatorProbe 写入 [10];为空时从 browserfp.NavigatorProbes 随机挑。
	NavigatorProbe string
	// SearchKeys 是 location.search 的 key 列表 ([15])。
	SearchKeys []string
	Rand       *rand.Rand
}

// DefaultOptions 返回测试用默认配置。
func DefaultOptions() Options {
	return Options{
		UserAgent:           browserfp.UserAgents[0],
		Languages:           []string{"zh-CN", "en-US", "zh", "en"},
		Platform:            "Win32",
		ScreenWidth:         1920,
		ScreenHeight:        1080,
		HardwareConcurrency: 12,
		Timezone:            "Asia/Shanghai",
		PageOpenedSeconds:   10,
		JSHeapSizeLimit:     4395630592,
	}
}

// Build25 生成 25 元素 fingerprint 数组(顺序/类型严格按浏览器真实)。
//
// 逐项对齐 2026-12-18 chatgpt.com HAR 中 sentinel SDK 的 c():
//
//	[0]  screen.width + screen.height            number
//	[1]  String(new Date)                        string (带本地化时区名)
//	[2]  performance.memory.jsHeapSizeLimit      number|null
//	[3]  Math.random() (caller 覆盖)             number
//	[4]  navigator.userAgent                     string
//	[5]  p(document.scripts[].src)               string|null
//	[6]  data-build / c/<hash>/_ 构建号           string
//	[7]  navigator.language                      string
//	[8]  navigator.languages.join(",")           string
//	[9]  Math.random() (caller 覆盖)             number
//	[10] `${key}\u2212${String(navigator[key])}`  string
//	[11] p(Object.keys(document))                string
//	[12] p(Object.keys(window))                  string
//	[13] performance.now()                       number
//	[14] 设备 id (caller 覆盖 / 每次新 UUID)      string
//	[15] location.search keys joined             string
//	[16] navigator.hardwareConcurrency           number
//	[17] performance.timeOrigin                  number
//	[18-24] "X in window" 检查                    number (7 个, 默认 0)
func Build25(opts Options) []any {
	r := opts.Rand
	if r == nil {
		r = rand.New(rand.NewSource(time.Now().UnixNano()))
	}

	profile := browserfp.Get()

	ua := opts.UserAgent
	if ua == "" {
		ua = profile.UserAgent
	}

	langs := opts.Languages
	if len(langs) == 0 {
		langs = strings.Split(browserfp.LanguageJoin(profile.Language), ",")
	}
	primaryLang := langs[0]

	w, h := opts.ScreenWidth, opts.ScreenHeight
	if w == 0 {
		w = profile.ScreenWidth
	}
	if h == 0 {
		h = profile.ScreenHeight
	}
	screenSum := w + h

	timezone := opts.Timezone
	if timezone == "" {
		timezone = profile.Timezone
	}
	var dateStr string
	if timezone != "" {
		if loc, err := time.LoadLocation(timezone); err == nil {
			dateStr = jsDateToString(time.Now().In(loc))
		}
	}
	if dateStr == "" {
		dateStr = jsDateToString(time.Now())
	}

	jsHeap := opts.JSHeapSizeLimit
	if jsHeap == 0 {
		jsHeap = profile.JSHeapSizeLimit
	}

	buildID := opts.BuildID
	if buildID == "" {
		buildID = browserfp.DefaultBuildID
	}
	langsStr := strings.Join(langs, ",")

	// [5] `p(Array.from(document.scripts).map(e=>e?.src).filter(Boolean))`
	// 浏览器脚本列表为空时该位置是 null。
	var scriptURL any
	switch {
	case opts.ScriptURL != "":
		scriptURL = opts.ScriptURL
	case opts.NilScriptURL:
		scriptURL = nil
	default:
		scriptURL = browserfp.ScriptURLs[r.Intn(len(browserfp.ScriptURLs))]
	}

	// [10] `${key}\u2212${String(navigator[key])}`
	navigatorProbe := opts.NavigatorProbe
	if navigatorProbe == "" {
		navigatorProbe = browserfp.NavigatorProbes[r.Intn(len(browserfp.NavigatorProbes))]
	}

	// [11] p(Object.keys(document))
	docKey := opts.RandomDocKey
	if docKey == "" {
		docKey = browserfp.DocumentKeys[r.Intn(len(browserfp.DocumentKeys))]
	}

	// [12] p(Object.keys(window))
	winKey := opts.RandomWindowKey
	if winKey == "" {
		winKey = browserfp.WindowKeys[r.Intn(len(browserfp.WindowKeys))]
	}

	// [13] performance.now()
	perfNow := opts.PerfNowMs
	if perfNow <= 0 {
		if opts.PageOpenedSeconds > 0 {
			perfNow = opts.PageOpenedSeconds * 1000
		} else {
			perfNow = 60_000 + r.Float64()*540_000
		}
	}

	// [14] 设备 id:SDK 每次调用重新生成一个 UUID。
	deviceID := opts.DeviceID
	if deviceID == "" {
		deviceID = uuid.NewString()
	}

	hwConc := opts.HardwareConcurrency
	if hwConc == 0 {
		hwConc = profile.HardwareConcurrency
	}

	// [17] performance.timeOrigin
	timeOrigin := float64(time.Now().UnixMilli()) - perfNow

	// [15] [...new URLSearchParams(location.search).keys()].join(",")
	searchJoined := ""
	if len(opts.SearchKeys) > 0 {
		searchJoined = strings.Join(opts.SearchKeys, ",")
	}

	// [18-24] "X in window" 检查 (ai/createPRNG/cache/data/solana/dump/InstallTrigger)
	windowProbes := [7]int{0, 0, 0, 0, 0, 0, 0}

	config := []any{
		screenSum,       // [0]  screen.width + screen.height
		dateStr,         // [1]  Date.toString()
		jsHeap,          // [2]  performance.memory.jsHeapSizeLimit
		0,               // [3]  Math.random() (caller 覆盖)
		ua,              // [4]  navigator.userAgent
		scriptURL,       // [5]  p(document.scripts[].src)
		buildID,         // [6]  data-build / script src 里的 c/<hash>/_
		primaryLang,     // [7]  navigator.language
		langsStr,        // [8]  navigator.languages.join(",")
		r.Float64(),     // [9]  Math.random() (caller 覆盖)
		navigatorProbe,  // [10] navigator 原型探测
		docKey,          // [11] p(Object.keys(document))
		winKey,          // [12] p(Object.keys(window))
		perfNow,         // [13] performance.now()
		deviceID,        // [14] 设备 id (caller 覆盖)
		searchJoined,    // [15] location.search keys
		hwConc,          // [16] navigator.hardwareConcurrency
		timeOrigin,      // [17] performance.timeOrigin
		windowProbes[0], // [18] ai in window
		windowProbes[1], // [19] createPRNG in window
		windowProbes[2], // [20] cache in window
		windowProbes[3], // [21] data in window
		windowProbes[4], // [22] solana in window
		windowProbes[5], // [23] dump in window
		windowProbes[6], // [24] InstallTrigger in window
	}
	return config
}

// ─── 时区辅助 ──────────────────────────────────────────────────────────────

func jsDateToString(t time.Time) string {
	head := t.Format("Mon Jan 02 2006 15:04:05")
	_, offset := t.Zone()
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	hours := offset / 3600
	minutes := (offset % 3600) / 60
	return fmt.Sprintf("%s GMT%s%02d%02d (%s)", head, sign, hours, minutes, jsTimeZoneDisplayName(t))
}

// jsZoneDisplayNames IANA 时区 → 浏览器本地化时区名 (标准时, 夏令时)。
// 抓包样本: Asia/Shanghai → "中国标准时间"。
var jsZoneDisplayNames = map[string][2]string{
	"Asia/Shanghai":       {"中国标准时间", "中国标准时间"},
	"Asia/Chongqing":      {"中国标准时间", "中国标准时间"},
	"Asia/Harbin":         {"中国标准时间", "中国标准时间"},
	"Asia/Hong_Kong":      {"香港标准时间", "香港标准时间"},
	"Asia/Macau":          {"澳门标准时间", "澳门标准时间"},
	"Asia/Taipei":         {"台北标准时间", "台北标准时间"},
	"Asia/Tokyo":          {"日本标准时间", "日本标准时间"},
	"Asia/Seoul":          {"대한민국 표준시", "대한민국 표준시"},
	"Asia/Singapore":      {"新加坡标准时间", "新加坡标准时间"},
	"Asia/Bangkok":        {"中南半岛标准时间", "中南半岛标准时间"},
	"Asia/Kolkata":        {"印度标准时间", "印度标准时间"},
	"Europe/London":       {"Greenwich Mean Time", "British Summer Time"},
	"Europe/Berlin":       {"Mitteleuropäische Normalzeit", "Mitteleuropäische Sommerzeit"},
	"Europe/Paris":        {"heure normale d'Europe centrale", "heure d'été d'Europe centrale"},
	"Europe/Moscow":       {"Москва, стандартное время", "Москва, летнее время"},
	"America/Los_Angeles": {"Pacific Standard Time", "Pacific Daylight Time"},
	"America/Denver":      {"Mountain Standard Time", "Mountain Daylight Time"},
	"America/Chicago":     {"Central Standard Time", "Central Daylight Time"},
	"America/New_York":    {"Eastern Standard Time", "Eastern Daylight Time"},
	"America/Sao_Paulo":   {"Horário Padrão de Brasília", "Horário de Verão de Brasília"},
	"Australia/Sydney":    {"Australian Eastern Standard Time", "Australian Eastern Daylight Time"},
	"UTC":                 {"Coordinated Universal Time", "Coordinated Universal Time"},
	"Etc/UTC":             {"Coordinated Universal Time", "Coordinated Universal Time"},
}

// jsTimeZoneDisplayName 复刻浏览器 Date.toString() 括号里的时区名。
func jsTimeZoneDisplayName(t time.Time) string {
	zone := t.Location().String()
	if pair, ok := jsZoneDisplayNames[zone]; ok {
		if t.IsDST() {
			return pair[1]
		}
		return pair[0]
	}
	if full := fullTzName(shortName(t)); full != "" {
		return full
	}
	return shortName(t)
}

func shortName(t time.Time) string {
	name, _ := t.Zone()
	return name
}

func fullTzName(short string) string {
	tzMap := map[string]string{
		"PDT":    "Pacific Daylight Time",
		"PST":    "Pacific Standard Time",
		"EDT":    "Eastern Daylight Time",
		"EST":    "Eastern Standard Time",
		"CDT":    "Central Daylight Time",
		"CST":    "Central Standard Time",
		"MDT":    "Mountain Daylight Time",
		"MST":    "Mountain Standard Time",
		"BST":    "British Summer Time",
		"GMT":    "Greenwich Mean Time",
		"UTC":    "Coordinated Universal Time",
		"JST":    "Japan Standard Time",
		"KST":    "Korea Standard Time",
		"AEST":   "Australian Eastern Standard Time",
		"AEDT":   "Australian Eastern Daylight Time",
		"NZST":   "New Zealand Standard Time",
		"NZDT":   "New Zealand Daylight Time",
		"CST_CN": "China Standard Time",
	}
	return tzMap[short]
}
