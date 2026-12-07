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
WORKDIR $GOPATH/src/go.rtnl.ai/go-service-template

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
RUN go build -o /go/bin/go-service-template \
  -ldflags="-X 'go.rtnl.ai/go-service-template/pkg.GitVersion=${GIT_REVISION}' -X 'go.rtnl.ai/go-service-template/pkg.BuildDate=${BUILD_DATE}'" \
  ./cmd/go-service-template

# Final stage
FROM ${FINAL_IMAGE} AS final

LABEL maintainer="go-service-template"
LABEL description="HTTP service built from go.rtnl.ai/go-service-template."

# Copy the service binary
COPY --from=builder /go/bin/go-service-template /usr/local/bin/go-service-template

# Copy the static assets
COPY --from=builder /go/src/go.rtnl.ai/go-service-template/pkg/web/static /var/www/html

ENV SVC_STATIC_SERVE=true
ENV SVC_STATIC_ROOT=/var/www/html
ENV SVC_STATIC_URL=/static

EXPOSE 8000

CMD [ "/usr/local/bin/go-service-template", "serve" ]
