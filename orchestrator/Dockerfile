# The web app is built first and embedded in the Go binary, so one process
# serves the API and the frontend from the same origin.
FROM node:24-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY api /src/api
COPY web ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/orchestrator ./cmd/orchestrator

FROM alpine:3
RUN apk add --no-cache git ca-certificates
COPY --from=build /out/orchestrator /usr/local/bin/orchestrator
# Same uid as the worker's user, so both can read and write task checkouts.
USER 1000:1000
ENV HOME=/tmp
ENTRYPOINT ["orchestrator"]
