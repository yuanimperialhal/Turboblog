FROM node:22-bookworm-slim AS web
WORKDIR /build/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-bookworm AS api
WORKDIR /build/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd/ cmd/
COPY backend/internal/ internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/turbo-blog ./cmd/server \
    && CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/migrate ./cmd/migrate

FROM alpine:3.22
WORKDIR /app/backend
COPY --from=api /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=api /build/turbo-blog ./turbo-blog
COPY --from=api /build/migrate ./migrate
COPY --from=web /build/frontend/dist /app/frontend/dist
COPY backend/data/example.json ./data/example.json
ENV HOST=0.0.0.0 \
    ENV_FILE="" \
    DIST_DIR=/app/frontend/dist \
    SEED_DATA_FILE=/app/backend/data/example.json \
    SQLITE_FILE=/data/turbo-blog-django.sqlite \
    UPLOAD_DIR=/data/uploads
EXPOSE 8080
CMD ["/app/backend/turbo-blog"]
