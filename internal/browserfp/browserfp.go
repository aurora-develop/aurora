package browserfp

import (
	cryptorand "crypto/rand"
	"encoding/binary"
	mathrand "math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ─── Language ──────────────────────────────────────────────────────────────

// Language 浏览器语言条目。
type Language struct {
	Code     string // "en-US"
	JoinList string // "en-US,en"
}

// Slice 返回 [][]string 的 []string 形式。
func (l Language) Slice() []string { return strings.Split(l.JoinList, ",") }

// LanguageJoin 返回 code 对应的 languagesJoin 字符串。
func LanguageJoin(code string) string {
	for _, l := range Languages {
		if l.Code == code {
			return l.JoinList
		}
	}
	return code + ",en"
}

// LanguageSlices 所有 Language 的 [][]string 形式。
func LanguageSlices() [][]string {
	out := make([][]string, len(Languages))
	for i, l := range Languages {
		out[i] = l.Slice()
	}
	return out
}

// ─── 通用数据池 ──────────────────────────────────────────────────────────

// UserAgents 与 Chrome 158 TLS profile 对齐的桌面 UA 池。
// 来源: 2026-12-18 chatgpt.com HAR (Codex WebView),UA 与 sec-ch-ua v="158" 同步。
var UserAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
}

// Languages 浏览器 navigator.languages 组合。
// zh-CN 条目对齐抓包: navigator.language=zh-CN, navigator.languages="zh-CN,en-US,zh,en"。
var Languages = []Language{
	{"zh-CN", "zh-CN,en-US,zh,en"},
	{"en-US", "en-US,en"},
	{"en-GB", "en-GB,en"},
	{"ja", "ja,en"},
	{"de", "de,en"},
	{"fr", "fr,en"},
	{"es", "es,en"},
	{"ko", "ko,en"},
}

// Platforms 当前启用的 Chrome 158 平台。
var Platforms = []string{"Win32"}

// DocumentKeys document 上 own-enumerable 属性名池 (Object.keys(document))。
// 抓包实测值只有 React 注入的两个 key,这里保留实测样本 + 同类变体。
var DocumentKeys = []string{
	"_reactListeningb9wwgegwca",
	"_reactListening8in7sfyhjvp",
	"_reactListeningo743lnnpvdg",
	"__reactContainer$5vjxjncu11",
	"__reactContainer$5pyziap1brc",
}

// WindowKeys window 全局 own-enumerable 属性名池 (Object.keys(window))。
// 实测样本: onseeking / location / onended / prompt / onpointermove。
var WindowKeys = []string{
	"onseeking", "location", "onended", "prompt", "onpointermove",
	"onfocus", "onblur", "onchange", "onclick", "onload", "onerror", "onresize",
	"onmouseover", "onmouseout", "onscroll", "onkeydown", "onkeyup", "onkeypress",
	"onpointerdown", "onpointerup", "onpointerover", "onpointerout", "onpointerenter",
	"onpointerleave", "onmousedown", "onmouseup", "onmousemove", "onwheel",
	"onpause", "onplay", "onplaying", "onwaiting", "ontimeupdate", "onvolumechange",
	"oncontextmenu", "ondrag", "ondragend", "ondragenter", "ondragleave",
	"ondragover", "ondragstart", "ondrop", "onsubmit", "onreset", "onselect",
	"onanimationend", "onanimationiteration", "onanimationstart",
	"ontransitionrun", "ontransitionstart", "ontransitionend", "ontransitioncancel",
}

// NavigatorProbes navigator 原型 own-key 探测,格式与 SDK 完全一致:
//
//	`${key}\u2212${String(navigator[key])}`
//
// 注意分隔符是 U+2212 (MINUS SIGN),不是 ASCII '-'。
var NavigatorProbes = []string{
	"devicePosture\u2212[object DevicePosture]",
	"productSub\u221220030107",
	"permissions\u2212[object Permissions]",
	"requestMediaKeySystemAccess\u2212function requestMediaKeySystemAccess() { [native code] }",
	"vibrate\u2212function vibrate() { [native code] }",
	"geolocation\u2212[object Geolocation]",
	"clipboard\u2212[object Clipboard]",
	"mediaDevices\u2212[object MediaDevices]",
	"windowControlsOverlay\u2212[object WindowControlsOverlay]",
	"credentials\u2212[object CredentialsContainer]",
	"bluetooth\u2212[object Bluetooth]",
	"usb\u2212[object USB]",
	"serial\u2212[object Serial]",
	"hid\u2212[object HID]",
	"presentation\u2212[object Presentation]",
	"storage\u2212[object StorageManager]",
	"serviceWorker\u2212[object ServiceWorkerContainer]",
	"mediaCapabilities\u2212[object MediaCapabilities]",
	"mediaSession\u2212[object MediaSession]",
	"keyboard\u2212[object Keyboard]",
	"locks\u2212[object LockManager]",
	"gpu\u2212[object GPU]",
	"userActivation\u2212[object UserActivation]",
	"scheduling\u2212[object Scheduling]",
	"vendorSub\u2212", "product\u2212Gecko", "vendor\u2212Google Inc.",
	"appCodeName\u2212Mozilla", "appName\u2212Netscape", "platform\u2212Win32",
	"webdriver\u2212false", "cookieEnabled\u2212true", "onLine\u2212true",
	"doNotTrack\u2212null", "pdfViewerEnabled\u2212true", "maxTouchPoints\u22120",
}

// ScriptURLs document.scripts 里的真实 script src 池,
// SDK 会从中随机挑一个写进 fingerprint[5]。
var ScriptURLs = []string{
	"https://chatgpt.com/cdn-cgi/challenge-platform/scripts/jsd/api.js?onload=jsdOnload",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/344106.3b9724f7df.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/602065.113fd0727a.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/405789.12b9fdf2c6.js",
	"https://chatgpt.com/cdn/assets/startup-v2/optimized/assets/412512.2f14ea6c4b.js",
}

// DefaultBuildID 是 document.documentElement[data-build] / script src 中
// `c/<hash>/_` 提取的构建号 (40 位 hex)。2026-12-18 抓包值。
const DefaultBuildID = "8867e76bce9f7edcfe86ee9183f5fa1a87a64b8c"

// AppVersion 前端 package 版本号 (遥测 version / user_agent_app_version)。
const AppVersion = "26.1217.91730"

// WebDeployment / DeploymentTrack / WebFrontend 是遥测上下文字段。
const (
	WebDeployment   = "codex-web"
	DeploymentTrack = "stable"
	WebFrontend     = "codex_webview"
	ServiceName     = "chatgpt-web-merge"
	EnvName         = "prod"
	// ClientSessionIDKey 是前端 telemetry 会话 id 的 localStorage key 语义占位。
	ClientSessionIDKey = "client_session_id"
)

// VendorForPlatform 返回 Chrome 的 navigator.vendor 值。
func VendorForPlatform(string) string {
	return "Google Inc."
}

// ─── Profile ──────────────────────────────────────────────────────────────

// Profile 浏览器指纹配置。
type Profile struct {
	UserAgent             string
	WebGLUnmaskedRenderer string
	WebGLUnmaskedVendor   string
	Language              string
	BuildID               string
	Platform              string
	Timezone              string
	ScreenWidth           int
	ScreenHeight          int
	ScreenAvailHeight     int
	ScreenColorDepth      int
	HardwareConcurrency   int
	DeviceMemory          int
	JSHeapSizeLimit       int64
	NetworkDownlink       float64
	NetworkRTT            int
	TimezoneOffset        int
	DevicePixelRatio      float64
}

type screenProfile struct {
	width      int
	height     int
	availInset int
	pixelRatio float64
}

type deviceProfile struct {
	userAgent           string
	platform            string
	language            Language
	timezone            string
	screens             []screenProfile
	hardwareConcurrency []int
	deviceMemory        []int
	jsHeapSizeLimit     []int64
}

var deviceProfiles = []deviceProfile{
	{
		userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
		platform:  "Win32",
		language:  Language{"zh-CN", "zh-CN,en-US,zh,en"},
		timezone:  "Asia/Shanghai",
		screens: []screenProfile{
			{1920, 1080, 40, 1.0},
			{1920, 1080, 40, 1.25},
			{2560, 1440, 40, 1.0},
			{1536, 864, 40, 1.25},
			{1366, 768, 40, 1.0},
		},
		// 抓包实测: navigator.hardwareConcurrency=12, jsHeapSizeLimit=4395630592
		hardwareConcurrency: []int{12, 8, 16, 24},
		deviceMemory:        []int{8, 4},
		jsHeapSizeLimit:     []int64{4_395_630_592, 4_294_967_296, 2_147_483_648},
	},
}

// ─── 全局单例 ──────────────────────────────────────────────────────────────

var (
	current  atomic.Pointer[Profile]
	initOnce sync.Once
)

// Init 启动时调用一次，生成全局唯一的 Profile。
func Init() {
	initOnce.Do(func() {
		current.Store(Generate(nil))
	})
}

// Get 返回全局唯一 Profile 的副本。未显式初始化时会惰性初始化。
func Get() *Profile {
	Init()
	profile := current.Load()
	if profile == nil {
		profile = Generate(nil)
		current.Store(profile)
	}
	clone := *profile
	return &clone
}

// Generate 从成套设备画像中随机生成 Profile。
func Generate(rng *mathrand.Rand) *Profile {
	return generateAt(rng, time.Now())
}

func generateAt(rng *mathrand.Rand, now time.Time) *Profile {
	if rng == nil {
		rng = newRand()
	}

	device := deviceProfiles[rng.Intn(len(deviceProfiles))]
	screen := device.screens[rng.Intn(len(device.screens))]
	webGLVendor, webGLRenderer := pickWebGL(rng, device.platform)

	return &Profile{
		UserAgent:             device.userAgent,
		WebGLUnmaskedVendor:   webGLVendor,
		WebGLUnmaskedRenderer: webGLRenderer,
		Language:              device.language.Code,
		BuildID:               DefaultBuildID,
		Platform:              device.platform,
		Timezone:              device.timezone,
		ScreenWidth:           screen.width,
		ScreenHeight:          screen.height,
		ScreenAvailHeight:     screen.height - screen.availInset,
		ScreenColorDepth:      24,
		HardwareConcurrency:   pickInt(rng, device.hardwareConcurrency),
		DeviceMemory:          pickInt(rng, device.deviceMemory),
		JSHeapSizeLimit:       pickInt64(rng, device.jsHeapSizeLimit),
		NetworkDownlink:       pickFloat(rng, networkDownlinks, 10),
		NetworkRTT:            pickRealisticRTT(rng),
		TimezoneOffset:        timezoneOffsetMinutes(device.timezone, now),
		DevicePixelRatio:      screen.pixelRatio,
	}
}

func newRand() *mathrand.Rand {
	var seedBytes [8]byte
	if _, err := cryptorand.Read(seedBytes[:]); err == nil {
		return mathrand.New(mathrand.NewSource(int64(binary.LittleEndian.Uint64(seedBytes[:]))))
	}
	return mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
}

func pickWebGL(rng *mathrand.Rand, platform string) (string, string) {
	type candidate struct {
		vendor   string
		renderer string
	}

	candidates := make([]candidate, 0, 32)
	for vendorIndex, vendor := range webglUnmaskedVendors {
		if vendorIndex >= len(webglUnmaskedRenderersMap) {
			break
		}
		for _, renderer := range webglUnmaskedRenderersMap[vendorIndex] {
			if webGLMatchesPlatform(platform, renderer) {
				candidates = append(candidates, candidate{vendor: vendor, renderer: renderer})
			}
		}
	}
	if len(candidates) == 0 {
		return "Google Inc. (Google)", "ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero) (0x0000C0DE)), SwiftShader driver)"
	}
	selected := candidates[rng.Intn(len(candidates))]
	return selected.vendor, selected.renderer
}

func webGLMatchesPlatform(platform, renderer string) bool {
	switch platform {
	case "Win32":
		return strings.Contains(renderer, "Direct3D11") || strings.Contains(renderer, "SwiftShader")
	case "MacIntel":
		return strings.Contains(renderer, "Metal Renderer")
	case "Linux x86_64":
		return strings.Contains(renderer, "Mesa ") ||
			strings.Contains(renderer, "radeonsi") ||
			strings.Contains(renderer, "NVIDIA Corporation")
	default:
		return false
	}
}

func timezoneOffsetMinutes(timezone string, now time.Time) int {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return 480
	}
	_, offsetSeconds := now.In(location).Zone()
	return -offsetSeconds / 60
}

func pickRealisticRTT(rng *mathrand.Rand) int {
	candidates := make([]int, 0, len(networkRTTs))
	for _, rtt := range networkRTTs {
		if rtt >= 50 && rtt <= 1000 {
			candidates = append(candidates, rtt)
		}
	}
	return pickInt(rng, candidates)
}

func pickFloat(rng *mathrand.Rand, opts []float64, fallback float64) float64 {
	if len(opts) == 0 {
		return fallback
	}
	return opts[rng.Intn(len(opts))]
}

func pickInt(rng *mathrand.Rand, opts []int) int {
	if len(opts) == 0 {
		return 0
	}
	return opts[rng.Intn(len(opts))]
}

func pickInt64(rng *mathrand.Rand, opts []int64) int64 {
	if len(opts) == 0 {
		return 0
	}
	return opts[rng.Intn(len(opts))]
}
