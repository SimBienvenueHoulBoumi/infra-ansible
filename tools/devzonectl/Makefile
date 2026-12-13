# Outil devzonectl : surveillance, sauvegardes, restauration et vérifications de la plateforme.
.PHONY: fmt vet test build
fmt:
	gofmt -l -w .
vet:
	go vet ./...
test:
	go test ./... -count=1
build:
	CGO_ENABLED=0 go build -trimpath -o bin/devzonectl ./cmd/devzonectl
