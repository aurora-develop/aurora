# syntax=docker/dockerfile:1.7
#
# ساخت چندمرحله‌ای با کش BuildKit برای سرعت بخشیدن به ساخت‌های تکراری:
# دانلود وابستگی و ساخت در یک مرحله انجام می‌شوند، زیرا دادهٔ cache mount
# در لایهٔ تصویر قرار نمی‌گیرد و با COPY --from قابل انتقال نیست.
# پوشه‌های کش Go در مخزن کش BuildKit نگه داشته می‌شوند.
# گردش ساخت برای معماری‌های linux/amd64 و linux/arm64 تنظیم شده است.
#
# ابتدا go.mod و go.sum کپی می‌شوند تا تغییر وابستگی‌ها کش دانلود را باطل کند.
ARG GO_VERSION=1.26.0

# ---- مرحلهٔ اول: ساخت برنامه ----
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src

# نخست فایل‌های فهرست وابستگی کپی می‌شوند تا کش بهتر استفاده شود.
COPY go.mod go.sum ./
# وابستگی‌ها در پوشهٔ کش Go دریافت می‌شوند.
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download -x

# سپس بقیهٔ کد کپی می‌شود.
COPY . .

# buildx هنگام ساخت چندمعماری این دو مقدار را تعیین می‌کند.
ARG TARGETOS TARGETARCH
# ساخت ایستا بدون CGO برای جلوگیری از مشکل پیوند میان‌معماری؛
# trimpath پیشوند مسیرهای محلی را از خروجی حذف می‌کند.
ENV CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH}

# کش Go نتیجهٔ ساخت‌های قبلی را در صورت امکان بازاستفاده می‌کند.
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    go build -trimpath -ldflags='-s -w -buildid=' -o /out/aurora .

# ---- مرحلهٔ دوم: تصویر اجرایی distroless بدون پوسته ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/aurora /aurora
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/aurora"]
