FROM node:22.14.0-alpine AS web
WORKDIR /web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26.5 AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api/v1/ api/v1/
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

FROM alpine:3.22.1
WORKDIR /app
COPY --from=backend /server /app/server
COPY --from=web /web/dist /app/web/dist
ENTRYPOINT ["/app/server","--listen","0.0.0.0:8080","--credentials-file","/run/credentials.json"]
