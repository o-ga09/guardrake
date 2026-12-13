# The image of every function. The worker needs the go command and git on the
# host, which the base images of Lambda lack.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /guardrake .

# Claude Code as it is published, with the libraries of C++ it needs on musl.
# It is mounted into the guests, whose image has none of them.
FROM golang:1.27-alpine AS claude
ARG CLAUDE_VERSION=2.1.346
ARG CLAUDE_SHA512=VpilL1Xw31Qhr4LjbvZHbF9dEPTnD2wiLN6QgKhH8F+dnMYefv3kJ6Lhh896kdm9d6YdMCGDIieWollh63y6JA==
RUN apk add --no-cache libgcc libstdc++ openssl
RUN wget -qO /tmp/claude.tgz "https://registry.npmjs.org/@anthropic-ai/claude-code-linux-arm64-musl/-/claude-code-linux-arm64-musl-${CLAUDE_VERSION}.tgz" \
 && [ "$(openssl dgst -sha512 -binary /tmp/claude.tgz | base64 | tr -d '\n')" = "${CLAUDE_SHA512}" ] \
 && mkdir -p /opt/claude/bin /opt/claude/lib \
 && tar xzf /tmp/claude.tgz -C /opt/claude/bin --strip-components=1 package/claude \
 && chmod 755 /opt/claude/bin/claude \
 && cp -L /usr/lib/libgcc_s.so.1 /usr/lib/libstdc++.so.6 /opt/claude/lib/

FROM golang:1.27-alpine
RUN apk add --no-cache git
COPY --from=claude /opt/claude /opt/claude
COPY --from=build /guardrake /usr/local/bin/guardrake
# Only /tmp is writable in a function.
ENV HOME=/tmp GOPATH=/tmp/gopath GOCACHE=/tmp/gocache XDG_CACHE_HOME=/tmp/cache GOTOOLCHAIN=local
ENTRYPOINT ["/usr/local/bin/guardrake"]
