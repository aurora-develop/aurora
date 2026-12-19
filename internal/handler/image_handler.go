package handler

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"aurora/httpclient"
	"aurora/httpclient/bogdanfinn"
	"aurora/internal/accounts"
	"aurora/internal/apierrors"
	"aurora/internal/chatgpt"
	"aurora/internal/config"
	"aurora/internal/httpstream"
	officialtypes "aurora/typings/official"

	"github.com/gin-gonic/gin"
)

type ImageHandler struct {
	accountPool *accounts.Pool
	cfg         *config.Config
}

func NewImageHandler(pool *accounts.Pool, cfg *config.Config) *ImageHandler {
	return &ImageHandler{accountPool: pool, cfg: cfg}
}

// ─── /v1/images/generations ──────────────────────────────────────

func (h *ImageHandler) Generations(c *gin.Context) {
	var request officialtypes.ImageGenerationRequest
	if err := c.BindJSON(&request); err != nil {
		apierrors.InvalidRequest(c, "Request must be proper JSON", err.Error())
		return
	}
	if request.Prompt == "" {
		apierrors.MissingParam(c, "prompt", "missing_required_parameter")
		return
	}

	account, ok := requireAccount(c, h.accountPool, h.cfg, "Images API", accounts.CapImageGenerate)
	if !ok {
		return
	}
	client := clientFor(account)
	turnStile, ok := initSentinel(c, h.accountPool, client, account)
	if !ok {
		return
	}

	job := newImageJob(c, client, account, turnStile, request.Prompt, request.Model, request.ResponseFormat, request.N)
	job.stream = httpstream.RequestStreamFlag(c, request.Stream)
	if job.stream {
		httpstream.WriteImageStreamHeader(c)
	}
	job.run(nil)
}

// ─── 图片生成任务 ─────────────────────────────────────────────────

const maxImagesPerRequest = 10

// imageJob 执行一次图片请求（生成 / 编辑 / 变体共用），并负责流式与非流式两种输出。
type imageJob struct {
	c              *gin.Context
	client         httpclient.AuroraHttpClient
	account        *accounts.Account
	turnStile      *chatgpt.TurnStile
	prompt         string
	model          string
	responseFormat string
	n              int
	stream         bool
}

func newImageJob(c *gin.Context, client httpclient.AuroraHttpClient, account *accounts.Account, turnStile *chatgpt.TurnStile, prompt, model, responseFormat string, n int) *imageJob {
	if responseFormat == "" {
		responseFormat = "b64_json"
	}
	return &imageJob{
		c: c, client: client, account: account, turnStile: turnStile,
		prompt: prompt, model: model, responseFormat: responseFormat,
		n: min(max(n, 1), maxImagesPerRequest),
	}
}

// imageFailure 描述一次失败。stream 是流式事件的附加字段，errType 用于非流式错误体。
type imageFailure struct {
	status  int
	errType string
	param   *string
	message string
	stream  gin.H
}

func (j *imageJob) fail(f imageFailure) {
	if j.stream {
		event := gin.H{"object": "image.generation.error", "message": f.message}
		for key, value := range f.stream {
			event[key] = value
		}
		httpstream.WriteImageStreamEvent(j.c, "image.generation.error", event)
		httpstream.WriteImageStreamDone(j.c)
		return
	}
	if f.status == 0 {
		f.status = http.StatusInternalServerError
	}
	apierrors.JSONError(j.c, errorStatus(f.status), f.errType, f.message, f.param, f.errType)
}

// upload 上传源图并返回引用；失败时已写出错误。
func (j *imageJob) upload(sources []editImageInput) ([]chatgpt.ImageEditReference, bool) {
	references := make([]chatgpt.ImageEditReference, 0, len(sources))
	for index, source := range sources {
		uploaded, status, err := chatgpt.UploadFile(j.client, j.account, j.account.Proxy, source.Filename, source.ContentType, source.Data)
		if err != nil {
			param := fmt.Sprintf("image[%d]", index)
			j.fail(imageFailure{
				status: status, errType: "image_upload_error", param: &param,
				message: "upload image failed: " + err.Error(), stream: gin.H{"index": index},
			})
			return nil, false
		}
		references = append(references, chatgpt.ImageEditReference{
			FileID:   uploaded.FileID,
			Width:    uploaded.Width,
			Height:   uploaded.Height,
			Size:     int(uploaded.Bytes),
			MimeType: uploaded.MimeType,
			Filename: uploaded.Filename,
		})
	}
	return references, true
}

// run 循环请求上游直到凑齐 n 张图片，并写出最终响应。references 为空时是纯文本生成。
func (j *imageJob) run(references []chatgpt.ImageEditReference) {
	var data []officialtypes.ImageGenerationData
	for i := 0; i < j.n && len(data) < j.n; i++ {
		position := gin.H{"index": i, "total": j.n}
		if j.stream {
			httpstream.WriteImageStreamChunk(j.c, i, j.n, j.model)
		}
		results, upstreamText, err := j.generate(references)
		if err != nil {
			j.fail(imageFailure{errType: "image_generation_error", message: err.Error(), stream: position})
			return
		}
		if len(results) == 0 && upstreamText != "" {
			j.fail(imageFailure{errType: "image_generation_error", message: "No image result found in response: " + upstreamText, stream: position})
			return
		}
		for _, result := range results[:min(len(results), j.n-len(data))] {
			item, err := j.convert(result)
			if err != nil {
				j.fail(imageFailure{errType: "image_download_error", message: err.Error(), stream: position})
				return
			}
			data = append(data, item)
			if j.stream {
				httpstream.WriteImageStreamResult(j.c, len(data)-1, j.n, j.model, []officialtypes.ImageGenerationData{item})
			}
		}
	}

	switch {
	case len(data) == 0:
		j.fail(imageFailure{errType: "image_generation_error", message: "No image result found in response"})
	case j.stream:
		httpstream.WriteImageStreamCompleted(j.c, j.model, data)
		httpstream.WriteImageStreamDone(j.c)
	default:
		j.c.JSON(http.StatusOK, officialtypes.NewImageGenerationResponse(data))
	}
}

func (j *imageJob) generate(references []chatgpt.ImageEditReference) ([]chatgpt.ImageGenerationResult, string, error) {
	if len(references) == 0 {
		return chatgpt.GeneratePictureConversationImages(j.client, j.account, j.turnStile, j.prompt, j.model, j.account.Proxy)
	}
	return chatgpt.GeneratePictureConversationImagesWithReferences(j.client, j.account, j.turnStile, j.prompt, j.model, j.account.Proxy, references)
}

// convert 按 response_format 转换单张结果，b64_json 缺失时下载原图编码。
func (j *imageJob) convert(result chatgpt.ImageGenerationResult) (officialtypes.ImageGenerationData, error) {
	item := officialtypes.ImageGenerationData{RevisedPrompt: j.prompt}
	if j.responseFormat != "b64_json" {
		item.URL = result.URL
		if item.URL == "" {
			item.B64JSON = result.B64JSON
		}
		return item, nil
	}
	item.B64JSON = result.B64JSON
	if item.B64JSON == "" && result.URL != "" {
		imageBytes, err := chatgpt.DownloadImageBytes(j.client, result.URL, j.account)
		if err != nil {
			return item, err
		}
		item.B64JSON = base64.StdEncoding.EncodeToString(imageBytes)
	}
	return item, nil
}

// ─── Image Edit / Variation types ────────────────────────────────

// editImageInput 一张待编辑/变体使用的源图,支持 multipart 文件上传与 JSON 引用。
type editImageInput struct {
	Data        []byte
	Filename    string
	ContentType string
}

func normalizeImageEditImages(rawImages []interface{}) []editImageInput {
	out := make([]editImageInput, 0, len(rawImages))
	for _, raw := range rawImages {
		switch v := raw.(type) {
		case *multipart.FileHeader:
			if v == nil {
				continue
			}
			f, err := v.Open()
			if err != nil {
				continue
			}
			data, err := io.ReadAll(f)
			f.Close()
			if err != nil || len(data) == 0 {
				continue
			}
			ct := v.Header.Get("Content-Type")
			if ct == "" {
				ct = "image/png"
			}
			name := v.Filename
			if name == "" {
				name = "image.png"
			}
			out = append(out, editImageInput{Data: data, Filename: name, ContentType: ct})
		case editImageInput:
			if len(v.Data) > 0 {
				out = append(out, v)
			}
		default:
			// JSON 形态的 image 引用由 collectImageEditSourcesFromValue 处理,这里跳过
		}
	}
	return out
}

func imageEditReadJSONImage(data []byte, filename, contentType string) (editImageInput, error) {
	if len(data) == 0 {
		return editImageInput{}, fmt.Errorf("image data is empty")
	}
	if filename == "" {
		filename = "image.png"
	}
	if contentType == "" {
		contentType = "image/png"
	}
	return editImageInput{Data: data, Filename: filename, ContentType: contentType}, nil
}

func imageEditDecodeDataURL(url string) (editImageInput, error) {
	comma := strings.Index(url, ",")
	if comma < 0 {
		return editImageInput{}, fmt.Errorf("invalid data URL")
	}
	header := url[:comma]
	payload := url[comma+1:]
	contentType := "image/png"
	if semi := strings.Index(header, ";"); semi > 5 {
		contentType = header[5:semi]
		if !strings.HasPrefix(contentType, "image/") {
			return editImageInput{}, fmt.Errorf("data URL must be an image, got %q", contentType)
		}
	}
	dec := base64.StdEncoding
	if strings.Contains(header, ";base64") {
		dec = base64.StdEncoding
	} else {
		dec = base64.URLEncoding
	}
	raw, err := dec.DecodeString(payload)
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return editImageInput{}, err
		}
		contentType = "image/png"
	}
	ext := "png"
	switch strings.ToLower(contentType) {
	case "image/jpeg":
		ext = "jpg"
	case "image/gif":
		ext = "gif"
	case "image/webp":
		ext = "webp"
	}
	return imageEditReadJSONImage(raw, "image_url."+ext, contentType)
}

func imageEditDownloadHTTPURL(client httpclient.AuroraHttpClient, url string) (editImageInput, error) {
	if client == nil {
		client = bogdanfinn.NewStdClient()
	}
	headers := httpclient.AuroraHeaders{
		"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
		"Accept":     "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8",
	}
	resp, err := client.Request(httpclient.GET, url, headers, nil, nil)
	if err != nil {
		return editImageInput{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return editImageInput{}, fmt.Errorf("download image failed: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return editImageInput{}, err
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	filename := "image_url"
	if idx := strings.LastIndex(url, "/"); idx >= 0 && idx < len(url)-1 {
		filename = url[idx+1:]
	}
	if dot := strings.Index(filename, "?"); dot >= 0 {
		filename = filename[:dot]
	}
	if filename == "" {
		filename = "image_url.png"
	}
	return imageEditReadJSONImage(data, filename, contentType)
}

func imageEditConvertURL(client httpclient.AuroraHttpClient, raw string) (editImageInput, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return editImageInput{}, false, nil
	}
	if strings.HasPrefix(raw, "data:") {
		item, err := imageEditDecodeDataURL(raw)
		return item, true, err
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		item, err := imageEditDownloadHTTPURL(client, raw)
		return item, true, err
	}
	// 非 URL、非 data URL:当 base64 处理
	item, err := imageEditReadJSONImage([]byte(raw), "image.png", "image/png")
	return item, true, err
}

// collectResponsesAPIParts 从 Responses API 风格的 input / content / messages 提取文本和图片。
func collectResponsesAPIParts(raw interface{}) (string, []string) {
	if raw == nil {
		return "", nil
	}
	var textParts []string
	var imageURLs []string

	appendFromContent := func(content interface{}) {
		switch c := content.(type) {
		case string:
			if strings.TrimSpace(c) != "" {
				textParts = append(textParts, c)
			}
		case []interface{}:
			for _, item := range c {
				part, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				partType := strings.ToLower(strings.TrimSpace(stringFromAny(part["type"])))
				switch partType {
				case "input_text", "text", "output_text":
					if s := stringFromAny(part["text"]); s != "" {
						textParts = append(textParts, s)
					}
				case "input_image", "image", "image_url":
					switch u := part["image_url"].(type) {
					case string:
						imageURLs = append(imageURLs, u)
					case map[string]interface{}:
						if s := stringFromAny(u["url"]); s != "" {
							imageURLs = append(imageURLs, s)
						}
					}
					if s := stringFromAny(part["url"]); s != "" {
						imageURLs = append(imageURLs, s)
					}
				}
			}
		}
	}

	switch v := raw.(type) {
	case string:
		textParts = append(textParts, v)
	case map[string]interface{}:
		appendFromContent(v["content"])
	case []interface{}:
		for _, item := range v {
			switch m := item.(type) {
			case string:
				textParts = append(textParts, m)
			case map[string]interface{}:
				partType := strings.ToLower(strings.TrimSpace(stringFromAny(m["type"])))
				if partType == "input_image" || partType == "image" || partType == "image_url" {
					switch u := m["image_url"].(type) {
					case string:
						imageURLs = append(imageURLs, u)
					case map[string]interface{}:
						if s := stringFromAny(u["url"]); s != "" {
							imageURLs = append(imageURLs, s)
						}
					}
					if s := stringFromAny(m["url"]); s != "" {
						imageURLs = append(imageURLs, s)
					}
					continue
				}
				appendFromContent(m["content"])
			}
		}
	}
	return strings.Join(textParts, "\n"), imageURLs
}

func stringFromAny(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// ─── /v1/images/edits 与 /v1/images/variations ───────────────────

func (h *ImageHandler) Edits(c *gin.Context) {
	h.runImageEditFlow(c, false)
}

func (h *ImageHandler) Variations(c *gin.Context) {
	h.runImageEditFlow(c, true)
}

func (h *ImageHandler) runImageEditFlow(c *gin.Context, asVariation bool) {
	contentType := strings.Split(c.GetHeader("Content-Type"), ";")[0]
	contentType = strings.ToLower(strings.TrimSpace(contentType))

	var imageSources []editImageInput
	var prompt, model, responseFormat string
	var n int
	var stream bool

	parseFormFields := func(promptVal, modelVal, nVal, responseFormatVal, streamVal string) {
		prompt = strings.TrimSpace(promptVal)
		model = strings.TrimSpace(modelVal)
		responseFormat = strings.TrimSpace(responseFormatVal)
		if nVal != "" {
			if v, err := strconv.Atoi(nVal); err == nil {
				n = v
			}
		}
		stream = httpstream.IsStreamTrue(streamVal)
	}

	if contentType == "application/json" {
		var body struct {
			Prompt         string                          `json:"prompt"`
			Model          string                          `json:"model"`
			N              int                             `json:"n"`
			Size           string                          `json:"size"`
			ResponseFormat string                          `json:"response_format"`
			Stream         bool                            `json:"stream"`
			Images         []officialtypes.ImageEditSource `json:"images,omitempty"`
			Image          *officialtypes.ImageEditSource  `json:"image,omitempty"`
			ImageURL       interface{}                     `json:"image_url,omitempty"`
			Input          interface{}                     `json:"input,omitempty"`
			Content        interface{}                     `json:"content,omitempty"`
			Messages       interface{}                     `json:"messages,omitempty"`
		}
		if err := c.BindJSON(&body); err != nil {
			apierrors.InvalidRequest(c, "Request must be proper JSON", err.Error())
			return
		}
		prompt = strings.TrimSpace(body.Prompt)
		model = body.Model
		n = body.N
		responseFormat = body.ResponseFormat
		stream = body.Stream

		// 仅当存在 http(s) 引用时才会用到，由 imageEditDownloadHTTPURL 按需创建
		var client httpclient.AuroraHttpClient

		for _, src := range body.Images {
			item, _, err := imageEditConvertURL(client, src.ImageURL)
			if err != nil {
				invalidParam(c, "images", "invalid image reference: "+err.Error(), "invalid_image")
				return
			}
			if len(item.Data) > 0 {
				imageSources = append(imageSources, item)
			}
		}
		if body.Image != nil {
			item, _, err := imageEditConvertURL(client, body.Image.ImageURL)
			if err != nil {
				invalidParam(c, "image", "invalid image reference: "+err.Error(), "invalid_image")
				return
			}
			if len(item.Data) > 0 {
				imageSources = append(imageSources, item)
			}
		}
		if body.ImageURL != nil {
			switch t := body.ImageURL.(type) {
			case string:
				item, _, err := imageEditConvertURL(client, t)
				if err == nil && len(item.Data) > 0 {
					imageSources = append(imageSources, item)
				}
			case map[string]interface{}:
				if u, ok := t["url"].(string); ok {
					item, _, err := imageEditConvertURL(client, u)
					if err == nil && len(item.Data) > 0 {
						imageSources = append(imageSources, item)
					}
				}
			}
		}

		promptFromParts, imageParts := collectResponsesAPIParts(body.Input)
		if len(imageParts) == 0 {
			if p, imgs := collectResponsesAPIParts(body.Content); len(imgs) > 0 {
				promptFromParts = p
				imageParts = imgs
			}
		}
		if len(imageParts) == 0 {
			if p, imgs := collectResponsesAPIParts(body.Messages); len(imgs) > 0 {
				promptFromParts = p
				imageParts = imgs
			}
		}
		for _, p := range imageParts {
			item, _, err := imageEditConvertURL(client, p)
			if err != nil {
				invalidParam(c, "input", "invalid image reference: "+err.Error(), "invalid_image")
				return
			}
			if len(item.Data) > 0 {
				imageSources = append(imageSources, item)
			}
		}
		if prompt == "" {
			prompt = strings.TrimSpace(promptFromParts)
		}
	} else {
		form, err := c.MultipartForm()
		if err != nil {
			apierrors.InvalidRequest(c, "Request must be multipart/form-data or application/json: "+err.Error(), "invalid_multipart")
			return
		}
		parseFormFields(
			strings.TrimSpace(c.PostForm("prompt")),
			strings.TrimSpace(c.PostForm("model")),
			c.PostForm("n"),
			strings.TrimSpace(c.PostForm("response_format")),
			c.PostForm("stream"),
		)
		rawSources := make([]interface{}, 0, 4)
		for _, key := range []string{"image", "image[]", "images", "images[]"} {
			if vs, ok := form.File[key]; ok {
				for _, fh := range vs {
					rawSources = append(rawSources, fh)
				}
			}
		}
		if vs, ok := form.Value["image_url"]; ok {
			for _, s := range vs {
				item, _, err := imageEditConvertURL(nil, s)
				if err == nil && len(item.Data) > 0 {
					imageSources = append(imageSources, item)
				}
			}
		}
		imageSources = append(imageSources, normalizeImageEditImages(rawSources)...)
	}

	if asVariation {
		if prompt == "" {
			prompt = "Generate a variation of the provided image(s). Return only the generated image, not a text description."
		}
	}

	if len(imageSources) == 0 {
		invalidParam(c, "image", "Missing required image input. Provide multipart 'image'/'images' field, or JSON 'image'/'images' field with image_url.", "missing_required_parameter")
		return
	}
	if !asVariation && prompt == "" {
		invalidParam(c, "prompt", "Missing required parameter: prompt", "missing_required_parameter")
		return
	}
	stream = httpstream.RequestStreamFlag(c, stream)

	account, ok := requireAccount(c, h.accountPool, h.cfg, "Images API", accounts.CapImageGenerate)
	if !ok {
		return
	}
	feature, capability := "Image edit", accounts.CapImageEdit
	if asVariation {
		feature, capability = "Image variation", accounts.CapImageVariation
	}
	if !account.Type.Satisfies(capability) {
		c.JSON(http.StatusForbidden, gin.H{"error": feature + " requires a logged-in ChatGPT account."})
		return
	}
	client := clientFor(account)
	turnStile, ok := initSentinel(c, h.accountPool, client, account)
	if !ok {
		return
	}

	job := newImageJob(c, client, account, turnStile, prompt, model, responseFormat, n)
	job.stream = stream
	if stream {
		httpstream.WriteImageStreamHeader(c)
	}
	references, ok := job.upload(imageSources)
	if !ok {
		return
	}
	job.run(references)
}
