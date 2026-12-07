# Dynamic builds
ARG BUILDER_IMAGE=dhi.io/golang:1.27-debian13-dev
ARG FINAL_IMAGE=dhi.io/golang:1.27-debian13

# Build stage
FROM --platform=${BUILDPLATFORM} ${BUILDER_IMAGE} AS builder

# Use modules for dependencies
WORKDIR $GOPATH/src/github.com/trisacrypto/leidex

COPY go.mod .
COPY go.sum .

# Install dependencies. No build or platform args are in scope yet, so this layer is
# shared by every target platform and stays cached until go.mod or go.sum change.
RUN go mod download && go mod verify

# Platform args
ARG TARGETOS
ARG TARGETARCH
ARG TARGETPLATFORM

# Set the build environment
ENV CGO_ENABLED=0
ENV GO111MODULE=on
ENV GOOS=${TARGETOS}
ENV GOARCH=${TARGETARCH}

# Copy the source code
COPY pkg/ pkg/
COPY cmd/ cmd/

# Build args are declared immediately before use: every RUN after an ARG is invalidated
# when the value changes, and GIT_REVISION changes on every commit.
ARG GIT_REVISION=""
ARG BUILD_DATE=""

# Build the service binary
RUN go build -o /go/bin/leidex \
  -ldflags="-X 'github.com/trisacrypto/leidex/pkg.GitVersion=${GIT_REVISION}' -X 'github.com/trisacrypto/leidex/pkg.BuildDate=${BUILD_DATE}'" \
  ./cmd/leidex

# Final stage
FROM ${FINAL_IMAGE} AS final

LABEL maintainer="Rotational Labs"
LABEL description="Provides an MCP server interface to the GLEIF database for counterparty resolution."

# Copy the service binary
COPY --from=builder /go/bin/leidex /usr/local/bin/leidex

EXPOSE 8000

CMD [ "/usr/local/bin/leidex", "serve" ]
