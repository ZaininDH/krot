# krot: один бинарник отдаёт панель и API; TLS и домен — на Nginx Proxy Manager.
# Сборка: docker build -t krot . ; запуск: docker run -d -p 8010:8010 -v krot-data:/data krot
FROM golang:1.26-alpine AS build
COPY . /src
WORKDIR /src
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /krot ./cmd/krot

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /krot /krot
# панель собирается отдельно (npm run build) и попадает в образ; без сборки
# каталог пустой и панель просто не отдаётся
COPY --from=build /src/web/dist /panel
EXPOSE 8010
ENV KROT_DATA=/data
ENTRYPOINT ["/krot", "serve", "--port", "8010", "--panel", "/panel"]
