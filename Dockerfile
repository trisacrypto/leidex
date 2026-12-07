# Dynamic builds
ARG BUILDER_IMAGE=dhi.io/golang:1.26-debian13-dev
ARG FINAL_IMAGE=dhi.io/golang:1.26-debian13

# Build stage
FROM --platform=${BUILDPLATFORM} ${BUILDER_IMAGE} AS builder

# Build args
ARG GIT_REVISION=""
ARG BUILD_DATE=""

# Platform args
ARG TARGETOS
ARG TARGETARCH
ARG TARGETPLATFORM

# Use modules for dependencies
WORKDIR $GOPATH/src/github.com/trisacrypto/leidex

COPY go.mod .
COPY go.sum .

# Set the build environment
ENV CGO_ENABLED=0
ENV GO111MODULE=on
ENV GOOS=${TARGETOS}
ENV GOARCH=${TARGETARCH}

# Install dependencies
RUN go mod download && go mod verify

# Copy the source code
COPY pkg/ pkg/
COPY cmd/ cmd/

# Build the service binary
RUN go build -o /go/bin/leidex \
  -ldflags="-X 'github.com/trisacrypto/leidex/pkg.GitVersion=${GIT_REVISION}' -X 'github.com/trisacrypto/leidex/pkg.BuildDate=${BUILD_DATE}'" \
  ./cmd/leidex

# Final stage
FROM ${FINAL_IMAGE} AS final

LABEL maintainer="leidex"
LABEL description="HTTP service built from github.com/trisacrypto/leidex."

# Copy the service binary
COPY --from=builder /go/bin/leidex /usr/local/bin/leidex

# Copy the static assets
COPY --from=builder /go/src/github.com/trisacrypto/leidex/pkg/web/static /var/www/html

ENV LEIDEX_STATIC_SERVE=true
ENV LEIDEX_STATIC_ROOT=/var/www/html
ENV LEIDEX_STATIC_URL=/static

EXPOSE 8000

CMD [ "/usr/local/bin/leidex", "serve" ]
