# The image of both functions. The worker needs the go command and git on the
# host, which the base images of Lambda lack.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /guardrake .

FROM golang:1.27-alpine
RUN apk add --no-cache git
COPY --from=build /guardrake /usr/local/bin/guardrake
# Only /tmp is writable in a function.
ENV HOME=/tmp GOPATH=/tmp/gopath GOCACHE=/tmp/gocache XDG_CACHE_HOME=/tmp/cache GOTOOLCHAIN=local
ENTRYPOINT ["/usr/local/bin/guardrake"]
