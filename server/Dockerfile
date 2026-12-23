FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/server ./cmd/katana-verifier ./cmd/katana-audit

# Includes CA certificates, which Neon and Resend need. Runs as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot AS base

FROM base AS verifier
COPY --from=build /out/katana-verifier /katana-verifier
ENTRYPOINT ["/katana-verifier"]

FROM base AS audit
COPY --from=build /out/katana-audit /katana-audit
ENTRYPOINT ["/katana-audit"]

# The API comes last: it is what a build without --target makes.
FROM base AS server
COPY --from=build /out/server /server
ENTRYPOINT ["/server"]
