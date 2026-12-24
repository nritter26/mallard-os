package main

import (
	"machine"
	"time"

	commands "mallard-os/internal/commands"
	"mallard-os/internal/console"
	"mallard-os/internal/device"
	"mallard-os/internal/hal"
	"mallard-os/internal/kernel"
	"mallard-os/internal/logger"
	"mallard-os/internal/memory"
	mallardruntime "mallard-os/internal/runtime"
	"mallard-os/internal/shell"
)

func main() {

	// Initialize runtime clock
	mallardruntime.Initialize()

	time.Sleep(3 * time.Second)

	log := logger.New(machine.Serial)

	// Initialize hardware devices
	usbConsole := hal.NewUSBConsole()

	// Create hardware-independent terminal
	terminal := console.New(usbConsole)

	// Initialize terminal logger
	terminalLog := console.NewLogger(terminal)

	// Configure status LED
	led := hal.NewGPIO(
		"status-led",
		hal.NewMachinePin(machine.GPIO21),
		hal.PinOutput,
	)

	// Register hardware devices with Device Manager
	deviceManager := device.NewManager()

	if err := deviceManager.Register(
		device.NewUSBConsoleAdapter(usbConsole, true),
	); err != nil {
		panic(err)
	}

	if err := deviceManager.Register(
		device.NewGPIOAdapter(led, true),
	); err != nil {
		panic(err)
	}

	// Register Memory Manager
	memoryManager := memory.NewManager()

	// Initialize Mallard-OS kernel
	mallardKernel := kernel.New()

	if err := mallardKernel.Register(deviceManager); err != nil {
		log.Log(logger.ERROR, "Kernel registration failed: "+err.Error())
		for {
			time.Sleep(time.Second)
		}
	}

	if err := mallardKernel.Register(memoryManager); err != nil {
		panic(err)
	}

	registry := shell.NewRegistry()

	if err := commands.Register(registry); err != nil {
		log.Log(logger.ERROR, "Command registration failed: "+err.Error())
		for {
			time.Sleep(time.Second)
		}
	}

	mallardShell := shell.NewShell(terminal, registry)

	if err := mallardKernel.Register(mallardShell); err != nil {
		log.Log(logger.ERROR, "Shell registration failed: "+err.Error())
		for {
			time.Sleep(time.Second)
		}
	}

	// Initialize kernel and registered subsystems
	log.Log(logger.INFO, "Initializing Mallard-OS kernel")

	if err := mallardKernel.Initialize(); err != nil {
		log.Log(logger.ERROR, "Kernel initialization failed: "+err.Error())
		for {
			time.Sleep(time.Second)
		}
	}

	log.Log(logger.INFO, "Mallard-OS kernel initialized")

	// Configure platform clock
	log.Log(logger.INFO, "Configuring platform clock")

	if err := machine.SetCPUFrequency(160_000_000); err != nil {
		log.Log(logger.ERROR, "Failed to set CPU frequency")
		for {
			time.Sleep(time.Second)
		}
	}

	freq, err := machine.GetCPUFrequency()
	if err != nil {
		log.Log(logger.ERROR, "Failed to read CPU frequency")
		for {
			time.Sleep(time.Second)
		}
	}

	println("[INFO] CPU frequency:", freq)

	log.Log(logger.INFO, "Mallard-OS hardware initialized")

	// Terminal startup
	_ = terminalLog.Info("Mallard-OS starting...")
	_ = terminalLog.Success("USB initialized")
	_ = terminalLog.Warn("Running without persistent storage")

	// Start kernel
	if err := mallardKernel.Start(); err != nil {
		log.Log(logger.ERROR, "Kernel startup failed: "+err.Error())
		for {
			time.Sleep(time.Second)
		}
	}

	log.Log(logger.INFO, "Mallard-OS kernel running")

	// Diagnostic: inspect ESP32-S3 MSPI registers
	dumpMSPIRegisters()

	// Main system loop
	lastBlink := time.Now()
	ledOn := false

	for {
		// Process shell input
		if err := mallardShell.Poll(); err != nil {
			log.Log(logger.ERROR, "Shell input error: "+err.Error())
		}

		// LED heartbeat
		if time.Since(lastBlink) >= time.Second {
			ledOn = !ledOn

			if err := led.Write(ledOn); err != nil {
				log.Log(logger.ERROR, "LED toggle failed")
			}

			lastBlink = time.Now()
		}

		time.Sleep(10 * time.Millisecond)
	}
}
