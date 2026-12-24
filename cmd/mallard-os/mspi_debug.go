//go:build esp32s3

package main

import (
	"fmt"
	"runtime/volatile"
	"unsafe"
)

const (
	spi0Base uintptr = 0x60003000
	spi1Base uintptr = 0x60002000
)

func readRegister(base uintptr, offset uintptr) uint32 {
	reg := (*volatile.Register32)(
		unsafe.Pointer(base + offset),
	)
	return reg.Get()
}

func dumpMSPIRegisters() {
	offsets := []struct {
		name   string
		offset uintptr
	}{
		{"CLOCK", 0x014},
		{"SRAM_CLK", 0x050},
		{"FLASH_DDR", 0x0E0},
		{"PSRAM_DDR", 0x0E4},
		{"CORE_CLK_SEL", 0x0EC},
		{"DATE", 0x3FC},
		{"SRAM_CMD", 0x044},
		{"CACHE_SCTRL", 0x040},
		{"SRAM_DRD_CMD", 0x048},
		{"SRAM_DWR_CMD", 0x04C},
		{"SMEM_AC", 0x0DC},
	}

	fmt.Println("\n--- ESP32-S3 MSPI REGISTER DUMP ---")

	for _, reg := range offsets {
		fmt.Printf(
			"SPI0 %-12s 0x%08X\n",
			reg.name,
			readRegister(spi0Base, reg.offset),
		)

		fmt.Printf(
			"SPI1 %-12s 0x%08X\n",
			reg.name,
			readRegister(spi1Base, reg.offset),
		)
	}

	fmt.Println("--- END REGISTER DUMP ---")
}
