FROM mirror-docker.runflare.com/library/golang:1.27.2-bookworm AS build
WORKDIR /src
ENV GOPROXY=https://mirror-go.runflare.com GOVCS=*:off GOTOOLCHAIN=local
ENV GOSUMDB="sum.golang.org https://mirror-go.runflare.com/sumdb/sum.golang.org"
COPY go.mod go.sum ./
RUN go mod download
COPY core/ core/
COPY commercepg/ commercepg/
COPY management/ management/
COPY storefront/ storefront/
COPY dashboard/ dashboard/
COPY providers/ providers/
COPY internal/ internal/
COPY cmd/ cmd/
ARG ENGINE_VERSION
RUN CGO_ENABLED=0 go build -ldflags="-X inshopa.ir/engine/internal/host.ReleaseVersion=${ENGINE_VERSION}" -mod=readonly -trimpath -o /engine ./cmd/engine
FROM scratch
ENV PATH=/
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /engine /engine
USER 10001:10001
ENTRYPOINT ["/engine"]
CMD ["serve"]
