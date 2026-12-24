TARGET := xiao-esp32s3
PORT := /dev/ttyACM0
PROGRAM := ./cmd/mallard-os

HOST_PACKAGES := \
	./internal/boot \
	./internal/device \
	./internal/kernel \
	./internal/memory

.PHONY: test build flash

test:
	go test $(HOST_PACKAGES)

build:
	tinygo build -target=$(TARGET) -o mallard-os.bin $(PROGRAM)

flash:
	tinygo flash -target=$(TARGET) -port=$(PORT) $(PROGRAM)
