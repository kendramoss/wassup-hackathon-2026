FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ocrcheck ./cmd/ocrcheck

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
ARG DEBIAN_SNAPSHOT=20261128T000000Z
RUN rm -f /etc/apt/sources.list.d/debian.sources \
 && printf 'deb [check-valid-until=no] http://snapshot.debian.org/archive/debian/%s/ bookworm main\ndeb [check-valid-until=no] http://snapshot.debian.org/archive/debian-security/%s/ bookworm-security main\n' "$DEBIAN_SNAPSHOT" "$DEBIAN_SNAPSHOT" > /etc/apt/sources.list \
 && apt-get -o Acquire::Check-Valid-Until=false update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      ca-certificates tzdata \
      tesseract-ocr=5.3.0-2 tesseract-ocr-eng=1:4.1.0-2 tesseract-ocr-osd=1:4.1.0-2 \
      poppler-utils=22.12.0-2+deb12u3 \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 65532 nonroot \
 && useradd --uid 65532 --gid 65532 --home-dir /home/nonroot --create-home --shell /usr/sbin/nologin nonroot \
 && test "$(tesseract --version 2>&1 | head -1)" = "tesseract 5.3.0" \
 && pdftoppm -v 2>&1 | grep -q "pdftoppm version 22.12.0" \
 && tesseract --list-langs 2>&1 | grep -qx eng \
 && tesseract --list-langs 2>&1 | grep -qx osd
# Precedent corpus: labels + facts sections of public CBP rulings (docs/DECISIONS.md D18).
COPY --from=build /src/data /data
WORKDIR /
COPY --from=build /server /server
COPY --from=build /ocrcheck /ocrcheck
USER 65532:65532
ENTRYPOINT ["/server"]
