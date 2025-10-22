all:
	CGO_ENABLED=0 go build -v -o image-auto-update .
