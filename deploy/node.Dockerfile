# The status node (go/cmd/node). Build context: go/
#   docker build -t holdup-node:dev -f deploy/node.Dockerfile go
FROM golang:1.23 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /node ./cmd/node

FROM alpine:3.20
# git for discovery (repo history); the mounted repo belongs to another user.
RUN apk add --no-cache git && git config --system --add safe.directory '*'
COPY --from=build /node /usr/local/bin/node
WORKDIR /data
ENTRYPOINT ["node"]
