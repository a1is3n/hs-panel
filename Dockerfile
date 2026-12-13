# Multi-stage build: web UI, then a static Go binary on a distroless base.
FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build/ ./internal/webui/dist/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/hs-panel ./cmd/hs-panel

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/hs-panel /usr/local/bin/hs-panel
USER 65532:65532
EXPOSE 8480
ENTRYPOINT ["/usr/local/bin/hs-panel"]
CMD ["-config", "/etc/hs-panel/config.yaml", "serve"]
