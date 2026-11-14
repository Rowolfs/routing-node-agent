test:
	go test -race ./...
	go vet ./...

build:
	CGO_ENABLED=0 go build -trimpath -o bin/agent ./cmd/agent

image:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/agent ./cmd/agent
	docker build -f Dockerfile.prebuilt -t backyard-routing-node-agent:dev bin

compose-check:
	docker compose config --quiet

postman:
	npx -y openapi-to-postmanv2 -s rules/api/openapi.yaml -o rules/api/postman.json -p
