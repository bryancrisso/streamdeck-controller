HOST ?= user@solitude
REMOTE_USER ?= $(shell echo $(HOST) | cut -d@ -f1)
BIN_DIR := bin

.PHONY: test build build-arm64 build-armv7 install-udev install-service deploy

test:
	go test -race -v ./... && go vet ./...

build:
	mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/pideck ./cmd/pideck

build-arm64:
	mkdir -p $(BIN_DIR)
	GOOS=linux GOARCH=arm64 go build -o $(BIN_DIR)/pideck-arm64 ./cmd/pideck

build-armv7:
	mkdir -p $(BIN_DIR)
	GOOS=linux GOARCH=arm GOARM=7 go build -o $(BIN_DIR)/pideck-armv7 ./cmd/pideck

install-udev:
	scp udev/99-streamdeck.rules $(HOST):/tmp/99-streamdeck.rules
	ssh -t $(HOST) "sudo mv /tmp/99-streamdeck.rules /etc/udev/rules.d/ && sudo usermod -aG plugdev \$$USER && sudo udevadm control --reload-rules && sudo udevadm trigger"

install-service:
	scp deploy/pideck.service $(HOST):/tmp/pideck@.service
	ssh -t $(HOST) "sudo mv /tmp/pideck@.service /etc/systemd/system/pideck@.service && sudo systemctl daemon-reload && sudo systemctl enable pideck@$(REMOTE_USER)"

deploy: build-arm64
	scp $(BIN_DIR)/pideck-arm64 $(HOST):/tmp/pideck
	ssh -t $(HOST) "sudo mv /tmp/pideck /usr/local/bin/pideck && sudo chmod +x /usr/local/bin/pideck && sudo systemctl restart pideck@$(REMOTE_USER)"
