#!/usr/bin/env bash

set -Eeuo pipefail

# Mallard-OS hardware configuration
TARGET="xiao-esp32s3"
PORT="/dev/ttyACM0"
PROGRAM="./cmd/mallard-os"

echo "======================================"
echo "          Mallard-OS"
echo "======================================"
echo "Target:  $TARGET"
echo "Port:    $PORT"
echo "Program: $PROGRAM"
echo "======================================"

# Verify dependencies
command -v tinygo >/dev/null 2>&1 || {
    echo "ERROR: TinyGo is not installed."
    exit 1
}

# Verify serial device
if [[ ! -e "$PORT" ]]; then
    echo "ERROR: Device not found: $PORT"
    exit 1
fi

# Build and flash
echo ""
echo "[1/2] Building and flashing Mallard-OS..."

tinygo flash \
    -target="$TARGET" \
    -port="$PORT" \
    "$PROGRAM"

echo ""
echo "[2/2] Opening serial monitor..."

sleep 2

tinygo monitor -port="$PORT"
