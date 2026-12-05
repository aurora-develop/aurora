# راهنمای فارسی API اورورا

این راهنما مسیرهای موجود در کد، روش احراز هویت و نمونه‌های curl را توضیح می‌دهد. در نمونه‌ها `http://localhost:8080` را با نشانی سرور خود جایگزین کنید.

## احراز هویت

برای مسیرهای محافظت‌شدهٔ `/v1/*` و `/backend-api/conversation` سرآیند زیر را بفرستید:

```text
Authorization: Bearer <توکن یا کلید سرویس>
```

مقدار احراز هویت بسته به تنظیم سرویس می‌تواند یکی از موارد زیر باشد:

- کلید دسترسی تعیین‌شده در متغیر محیطی `Authorization`.
- توکن دسترسی ChatGPT؛ توکن JWT معمولاً با `eyJhbGciOiJSUzI1NiI` آغاز می‌شود.
- شناسهٔ دستگاه با قالب UUID برای حساب ناشناس؛ این نوع حساب فقط برای گفت‌وگوی محدود مناسب است و از فایل، تصویر، TTS و امکانات نیازمند ورود پشتیبانی نمی‌کند.

بارگذاری و پرسش از فایل، ساخت تصویر و TTS به توکن دسترسی معتبر حساب واردشده نیاز دارند. می‌توانید توکن‌ها را هر کدام در یک خط از `access_tokens.txt` قرار دهید تا سرویس از مجموعهٔ حساب‌ها استفاده کند، یا توکن بیرونی را همراه درخواست بفرستید. در صورت تنظیم کلید سرویس، نخست کلید و سپس توکن بیرونی را با یک فاصله در سرآیند بگذارید.

## مسیرهای دریافت توکن
برای حساب دارای فضای کاری تیمی می‌توان شناسهٔ `ChatGPT-Account-ID` را در قالب پشتیبانی‌شدهٔ سرآیند ارسال کرد:

شناسهٔ فضای کاری را فقط در صورت نیاز و داشتن دسترسی معتبر بفرستید.

`Authorization: Bearer <توکن>,<ChatGPT-Account-ID>`؛ اگر شناسه را نفرستید، فضای کاری تیمی انتخاب نمی‌شود.

### تبدیل `refresh_token` به `access_token`

```bash
curl --location 'http://localhost:8080/auth/refresh' \
--header 'Content-Type: application/json' \
--data '{
  "refresh_token": "YOUR_REFRESH_TOKEN"
}'
```

### تبدیل `session_token` به `access_token`

```bash
curl --location 'http://localhost:8080/auth/session' \
--header 'Content-Type: application/json' \
--data '{
  "session_token": "YOUR_SESSION_TOKEN"
}'
```

پاسخ شامل `access_token` است؛ `/auth/session` همچنین `session_token` معتبر را برمی‌گرداند.

## Chat Completions

در مثال‌های مسیرهای محافظت‌شده، فرض بر این است که کلید سرویس را در متغیر `Authorization` گذاشته‌اید و حساب واردشده در مجموعهٔ توکن‌ها موجود است. `YOUR_SERVICE_KEY` را با کلید خود جایگزین کنید. اگر از توکن بیرونی استفاده می‌کنید، طبق بخش احراز هویت آن را پس از کلید و یک فاصله بفرستید.

```bash
curl --location 'http://localhost:8080/v1/chat/completions' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "auto",
  "messages": [
    {"role": "user", "content": "سلام، این یک آزمایش است!"}
  ],
  "stream": true
}'
```

## فراخوانی ابزارها

نسخهٔ وب ChatGPT فراخوانی تابع به قالب OpenAI را به صورت بومی ارائه نمی‌کند. اورورا با قرارداد متنی `<tool_call>{...}</tool_call>` این رفتار را شبیه‌سازی می‌کند: با دریافت `tools`، دستور قالب را به پیام راهنما می‌افزاید و خروجی مدل را به `tool_calls` تبدیل می‌کند. اجرای تابع بر عهدهٔ برنامهٔ درخواست‌کننده است.

### تعریف ابزار و ارسال درخواست

```bash
curl --location 'http://localhost:8080/v1/chat/completions' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "auto",
  "messages": [
    {"role": "user", "content": "فایل‌های پوشهٔ جاری را فهرست کن"}
  ],
  "tools": [{
    "type": "function",
    "function": {
      "name": "bash",
      "description": "دستور شل را اجرا کن و خروجی را برگردان",
      "parameters": {
        "type": "object",
        "properties": {
          "command": {"type": "string", "description": "دستوری که باید اجرا شود"}
        },
        "required": ["command"]
      }
    }
  }]
}'
```

اگر مدل ابزار بخواهد، مقدار `finish_reason` برابر `tool_calls` و فهرست فراخوانی‌ها در `choices[0].message.tool_calls` خواهد بود:

```json
{
  "id": "chatcmpl-xxx",
  "object": "chat.completion",
  "choices": [{
    "index": 0,
    "message": {
      "role": "assistant",
      "content": null,
      "tool_calls": [{
        "index": 0,
        "id": "call_a1b2c3d4",
        "type": "function",
        "function": {
          "name": "bash",
          "arguments": "{\"command\":\"ls -la\"}"
        }
      }]
    },
    "finish_reason": "tool_calls"
  }],
  "usage": {"prompt_tokens": 123, "completion_tokens": 18, "total_tokens": 141}
}
```

### بازگرداندن نتیجهٔ ابزار به مدل

برنامهٔ درخواست‌کننده دستور `bash` را اجرا می‌کند؛ **این سرویس دستور را اجرا نمی‌کند**. سپس نتیجه در پیام دارای `role: tool` به درخواست بعدی افزوده می‌شود:

```bash
curl --location 'http://localhost:8080/v1/chat/completions' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "auto",
  "messages": [
    {"role": "user", "content": "فایل‌های پوشهٔ جاری را فهرست کن"},
    {"role": "assistant", "content": null, "tool_calls": [{
      "id": "call_a1b2c3d4",
      "type": "function",
      "function": {"name": "bash", "arguments": "{\"command\":\"ls -la\"}"}
    }]},
    {"role": "tool", "tool_call_id": "call_a1b2c3d4", "name": "bash", "content": "README.md\nmain.go\n"}
  ],
  "tools": [{
    "type": "function",
    "function": {
      "name": "bash",
      "description": "دستور شل را اجرا کن و خروجی را برگردان",
      "parameters": {"type": "object", "properties": {"command": {"type": "string"}}, "required": ["command"]}
    }
  }]
}'
```

پس از دریافت نتیجه، مدل می‌تواند پاسخ متنی نهایی با `finish_reason: stop` برگرداند.

### tool_choice

رفتار فراخوانی ابزار با `tool_choice` کنترل می‌شود:

- `"auto"`(پیش‌فرض):مدل دربارهٔ فراخوانی تصمیم می‌گیرد
- `"none"`:فراخوانی ابزار ممنوع است
- `"any"`:دست‌کم یک ابزار باید فراخوانی شود
- `{"type":"function","function":{"name":"bash"}}`:ابزار مشخص‌شده باید فراخوانی شود

```json
{
  "tool_choice": {"type": "function", "function": {"name": "bash"}},
  "tools": [...]
}
```

### متغیرهای محیطی

| متغیر | پیش‌فرض | توضیح |
|---|---|---|
| `TOOL_CALLING_ENABLED` | `true` | با `false`، فیلد `tools` نادیده گرفته و شبیه‌سازی غیرفعال می‌شود |
| `REFUSAL_RETRIES` | `3` | حداکثر تلاش مجدد هنگام امتناع مدل در حالت ابزار |
| `DEBUG_TOOL_LOG` | _(خالی)_ | با تعیین مسیر فایل، متن و نتیجهٔ پردازش ابزار برای اشکال‌زدایی ثبت می‌شود |

### محدودیت‌ها

- **خروجی غیرجریانی:** حالت ابزار برای تشخیص امتناع و تلاش مجدد به پاسخ کامل نیاز دارد و `stream=false` را تحمیل می‌کند. حتی با درخواست `stream: true`، یک پاسخ ChatCompletion دریافت می‌شود.
- **بدون اجرای ابزار در سرور:** اورورا فقط قالب را تبدیل می‌کند؛ اجرای ابزار با برنامهٔ درخواست‌کننده است.
- **تلاش مجدد ابزار:** پیاده‌سازی فعلی چرخهٔ «شکست اجرای ابزار و تلاش مجدد» را مدیریت نمی‌کند؛ برنامهٔ درخواست‌کننده باید گفت‌وگو را دوباره ارسال کند.

## Responses API

`/v1/responses` همان شبیه‌سازی ابزار را با ساختار تخت `tools`، خروجی `function_call` و بازگشت `function_call_output` پشتیبانی می‌کند. ادامهٔ زنجیره با `previous_response_id` انجام می‌شود.

```bash
curl --location 'http://localhost:8080/v1/responses' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "auto",
  "instructions": "کوتاه و به فارسی پاسخ بده.",
  "input": "مسیرهای پشتیبانی‌شدهٔ اورورا را خلاصه کن.",
  "stream": false
}'
```

### ابزارها در Responses

```json
{
  "model": "gpt-5",
  "input": "فایل README.md را بخوان",
  "tools": [{
    "type": "function",
    "name": "read_file",
    "description": "خواندن فایل",
    "parameters": {
      "type": "object",
      "properties": {"path": {"type": "string"}},
      "required": ["path"]
    },
    "strict": true
  }],
  "stream": true
}
```

فراخوانی ابزار در `output[].type = "function_call"` برمی‌گردد. پس از اجرای آن، نتیجه را در `input` درخواست بعدی همراه شناسهٔ پاسخ قبلی بفرستید:

```json
{
  "model": "gpt-5",
  "previous_response_id": "resp_...",
  "input": [{
    "type": "function_call_output",
    "call_id": "call_...",
    "output": "محتوای فایل"
  }],
  "tools": [{"type": "function", "name": "read_file", "parameters": {"type": "object"}}],
  "stream": true
}
```

ترتیب رویدادهای جریانی ابزار چنین است: `response.created` → `response.output_item.added` → `response.function_call_arguments.delta` → `response.function_call_arguments.done` → `response.output_item.done` → `response.completed`.

### ترتیب رویدادهای جریانی Responses

با `stream: true` سرور رویدادهای SSE زیر را برمی‌گرداند:

```
event: response.created
data: {"type":"response.created","response":{...,"status":"in_progress"}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning",...}}

event: response.reasoning_text.delta     ← متن استدلال، فقط در مدل‌های دارای این خروجی
data: {"type":"response.reasoning_text.delta","delta":"..."}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":1,"item":{"type":"message",...}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","delta":"..."}

event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"reasoning","status":"completed",...}}

event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"message","status":"completed",...}}

event: response.completed
data: {"type":"response.completed","response":{...,"usage":{...}}}
```

### پارامترهای Responses

| پارامتر | نوع | توضیح |
|---|---|---|
| `reasoning.effort` | string | سطح استدلال:`none` / `minimal` / `low` / `medium` / `high` / `xhigh` / `max`، به مقادیر سرویس بالادستی نگاشت می‌شود: `low` / `medium` / `high` |
| `store` | bool | ذخیرهٔ پاسخ؛ پیش‌فرض `false` |
| `stream_options` | object | گزینه‌های پاسخ جریانی |

### فیلدهای مصرف توکن

```json
{
  "usage": {
    "input_tokens": 100,
    "input_tokens_details": { "cached_tokens": 80, "cache_write_tokens": 20 },
    "output_tokens": 50,
    "output_tokens_details": { "reasoning_tokens": 30 },
    "total_tokens": 150
  }
}
```

توجه: `cached_tokens` و `cache_write_tokens` **مقادیر شبیه‌سازی‌شده** بر اساس اثرانگشت متن و اعتبار پنج‌دقیقه‌ای هستند؛ سرویس بالادستی آمار واقعی کش را برنمی‌گرداند.

### زمان‌بندی پاسخ

رویداد جریانی `response.completed` فیلدهای زمانی زیر را دارد:

- `ms_since_start`: مدت از آغاز تا پایان درخواست بر حسب میلی‌ثانیه
- `ms_ttft`: مدت تا نخستین قطعهٔ متن خروجی بر حسب میلی‌ثانیه

## فهرست مدل‌ها

`GET /v1/models` در هر درخواست، فهرست را از `/backend-api/models` دریافت می‌کند و `models[].slug` را به `data[].id` تبدیل می‌کند؛ شناسه‌های تکراری یا خالی حذف می‌شوند. فهرست ثابت در کد استفاده نمی‌شود.

- هنگام استفاده از کلید سرویس، حساب واردشدهٔ در دسترس از مجموعه انتخاب می‌شود؛ حساب UUID ناشناس از این مسیر پشتیبانی نمی‌کند.
- توکن بیرونی تابع تنظیم `ENABLE_EXTERNAL_TOKEN` است. در صورت داشتن دسترسی می‌توان فضای کاری را با `ChatGPT-Account-ID` انتخاب کرد. اگر کلید سرویس تنظیم شده باشد، شکل سرآیند توکن بیرونی `Authorization: Bearer SERVICE_KEY ACCESS_TOKEN` است.
- فهرست به حساب انتخاب‌شده، اشتراک و فضای کاری بستگی دارد؛ گردش میان حساب‌ها ممکن است فهرست‌های متفاوتی بدهد.
- `object` مقدار `model` و `owned_by` مقدار `openai` دارد؛ چون زمان ساخت از بالادستی نمی‌رسد، `created` برابر `0` است.
- خطای HTTP بالادستی با وضعیت مربوط برمی‌گردد؛ خطای شبکه یا پاسخ نامعتبر `502` و نبود حساب واردشده `401` برمی‌گرداند. فهرست ثابت جایگزین نمی‌شود.

نمونهٔ پاسخ؛ شناسهٔ مدل صرفاً نمایشی است:

```json
{"object":"list","data":[{"id":"upstream-model-slug","object":"model","created":0,"owned_by":"openai"}]}
```

```bash
curl --location 'http://localhost:8080/v1/models' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY'
```

## بارگذاری و پرسش از فایل

بارگذاری فایل:

```bash
curl --location 'http://localhost:8080/v1/files' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--form 'purpose="assistants"' \
--form 'file=@"/path/to/test.pdf"'
```

برای پرسش بعدی از `id` یا `file_id` دریافتی استفاده کنید:

```bash
curl --location 'http://localhost:8080/v1/chat/completions' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "auto",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "input_file", "file_id": "file-xxx"},
      {"type": "text", "text": "این فایل را خلاصه کن"}
    ]
  }],
  "stream": false
}'
```

## ساخت تصویر

```bash
curl --location 'http://localhost:8080/v1/images/generations' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "gpt-image-2",
  "prompt": "یک گربهٔ نارنجی با عینک آفتابی، هنر دیجیتال",
  "n": 1,
  "size": "1024x1024",
  "response_format": "url"
}'
```

برای خروجی base64 مقدار `response_format` را `b64_json` بگذارید. اگر آن را نفرستید، پیش‌فرض `b64_json` است.

### خروجی جریانی SSE

مسیرهای ساخت و ویرایش تصویر از خروجی جریانی SSE پشتیبانی می‌کنند. یکی از روش‌های زیر را به کار ببرید:

- در بدنهٔ JSON بفرستید: `"stream": true`
- پارامتر نشانی: `?stream=true`
- در دادهٔ فرم بفرستید: `stream=true`

ترتیب رویدادها:

```
event: image.generation.chunk
data: {"object":"image.generation.chunk","index":0,"total":1,"progress_text":"Generating image 1/1 ..."}

event: image.generation.result
data: {"object":"image.generation.result","index":0,"b64_json":"..."}

event: image.generation.completed
data: {"object":"image.generation.completed","data":[{...}]}

data: [DONE]
```

هنگام خطا، رویداد `image.generation.error` و سپس `data: [DONE]` فرستاده می‌شود.

## ویرایش و ساخت تصویر مشابه

`/v1/images/edits` دو کاربرد دارد:

- **ویرایش:** تصویر مرجع و `prompt` را بفرستید تا تصویر طبق دستور تغییر کند.
- **ساخت تصویر مشابه:** اگر `prompt` نباشد، سرویس یک دستور پیش‌فرض انگلیسی به بالادستی می‌فرستد تا تصویر مشابه تولید شود. این دستور بخشی از رفتار برنامه است و ترجمهٔ مستندات آن را تغییر نمی‌دهد.

می‌توان چند تصویر مرجع فرستاد. قالب‌های ورودی پشتیبانی‌شده:

- `multipart/form-data`: فیلدهای `image`، `image[]`، `images`، `images[]` یا `image_url` (شامل URL یا نشانی `data:`).
- `application/json`: فیلد `image_url` به صورت رشته یا شیء `{ "url": "..." }`؛ آرایهٔ `images` یا فیلد `image`. قالب `input`، `content` یا `messages` در Responses نیز پذیرفته می‌شود؛ `input_image` تصویر را معرفی می‌کند و `input_text` به متن راهنما افزوده می‌شود.

### نمونهٔ ویرایش تصویر

```bash
curl --location 'http://localhost:8080/v1/images/edits' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--form 'prompt="گربه را به سگ شیبا تبدیل کن"' \
--form 'model="gpt-image-2"' \
--form 'n=1' \
--form 'response_format="url"' \
--form 'image=@"/path/to/cat.png"'
```

### نمونهٔ ساخت تصویر مشابه

```bash
curl --location 'http://localhost:8080/v1/images/edits' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--form 'n=2' \
--form 'response_format="b64_json"' \
--form 'image=@"/path/to/source.png"'
```

### چند تصویر مرجع با قالب Responses

```bash
curl --location 'http://localhost:8080/v1/images/edits' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "gpt-image-2",
  "n": 1,
  "response_format": "url",
  "input": [
    {
      "role": "user",
      "content": [
        {"type": "input_text", "text": "شخصیت تصویر اول را در صحنهٔ تصویر دوم قرار بده"},
        {"type": "input_image", "image_url": "https://example.com/character.png"},
        {"type": "input_image", "image_url": "https://example.com/scene.png"}
      ]
    }
  ]
}'
```

ساختار پاسخ مانند `/v1/images/generations` است: `{ "created": 0, "data": [{ "b64_json": "...", "revised_prompt": "..." }] }`، با `response_format: "url"` فیلد `url` جای `b64_json` قرار می‌گیرد.

## تبدیل متن به گفتار

```bash
curl --location 'http://localhost:8080/v1/audio/speech' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "model": "tts-1",
  "input": "سلام، این یک آزمایش است!",
  "voice": "alloy",
  "response_format": "mp3"
}' \
--output speech.mp3
```

صداهای پشتیبانی‌شده شامل `alloy`، `ash`، `coral`، `echo`، `fable`، `onyx`، `nova`، `sage` و `shimmer` هستند. قالب‌های خروجی `mp3`، `opus`، `aac`، `flac`، `wav` و `pcm` هستند؛ بالادستی ممکن است بعضی قالب‌ها را در عمل به صورت AAC برگرداند.

## پیاده‌سازی گفتار

فایل صوتی را به متن تبدیل می‌کند و شکل درخواست آن با `/v1/audio/transcriptions` سازگار طراحی شده است.

### درخواست

```bash
curl --location 'http://localhost:8080/v1/audio/transcriptions' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--form 'file=@"/path/to/audio.mp3"' \
--form 'model="whisper-1"' \
--form 'language="fa"' \
--form 'response_format="json"'
```

| پارامتر | نوع | پیش‌فرض | توضیح |
|---|---|---|---|
| `file` | file | الزامی | فایل صوتی؛ مانند mp3، wav، m4a، ogg یا flac؛ حداکثر ۵۰ مگابایت |
| `model` | string | `whisper-1` | نام مدل |
| `language` | string | اختیاری | کد زبان ISO، مانند `fa` یا `en` |
| `prompt` | string | اختیاری | متن راهنما، حداکثر ۱۰۰۰ نویسه |
| `response_format` | string | `json` | قالب خروجی:`json` / `text` / `verbose_json` |
| `temperature` | float | اختیاری | دمای نمونه‌گیری |

### پاسخ

`response_format=json`(پیش‌فرض):
```json
{
  "text": "متن پیاده‌شده"
}
```

`response_format=text`:
```
متن سادهٔ پیاده‌شده
```

`response_format=verbose_json`:
```json
{
  "task": "transcribe",
  "language": "fa",
  "duration": 0,
  "text": "متن پیاده‌شده",
  "segments": [],
  "words": []
}
```

> **توجه:** قالب‌های `srt` و `vtt` فعلاً پشتیبانی نمی‌شوند؛ بالادستی زمان‌بندی لازم را برنمی‌گرداند.

## ترجمهٔ صوت

فایل صوتی را به انگلیسی ترجمه می‌کند و شکل درخواست آن با `/v1/audio/translations` سازگار طراحی شده است.

```bash
curl --location 'http://localhost:8080/v1/audio/translations' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--form 'file=@"/path/to/audio.mp3"' \
--form 'model="whisper-1"' \
--form 'response_format="json"'
```

پارامترها مانند پیاده‌سازی گفتارند، ولی `language` پذیرفته نمی‌شود.

## عبور درخواست خام گفت‌وگو

```bash
curl --location 'http://localhost:8080/backend-api/conversation' \
--header 'Content-Type: application/json' \
--header 'Authorization: Bearer YOUR_SERVICE_KEY' \
--data '{
  "action": "next",
  "model": "auto",
  "messages": [{
    "id": "00000000-0000-0000-0000-000000000001",
    "author": {"role": "user"},
    "content": {"content_type": "text", "parts": ["hello"]}
  }],
  "parent_message_id": "00000000-0000-0000-0000-000000000000",
  "timezone_offset_min": -480,
  "history_and_training_disabled": true
}'
```

## نکات و محدودیت‌ها

- مدل‌های افزونه‌ای و `gpt-4-plugins` حذف شده‌اند و افزونه‌های قدیمی ChatGPT پشتیبانی نمی‌شوند.
- تصویر، TTS و فایل به توکن دسترسی حساب واردشده نیاز دارند؛ حساب UUID ناشناس کافی نیست.
- **حساب UUID ناشناس خروجی جریانی ندارد.** مسیر WebSocket مربوط به گفت‌وگوی جریانی به توکن دسترسی نیاز دارد و حساب ناشناس با خطای ۴۰۱ روبه‌رو می‌شود؛ بنابراین درخواست `stream: true` برای آن به پاسخ غیرجریانی تبدیل می‌شود.
- `STREAM_MODE=false` خروجی جریانی Chat Completions را غیرفعال می‌کند.
- این پروژه واسط غیررسمی قابلیت‌های وب ChatGPT است و تلاش می‌کند قالب API اوپن‌ای‌آی را رعایت کند، اما سرویس رسمی OpenAI نیست.
