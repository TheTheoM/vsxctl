# VSX Control Client

A Go program for controlling and monitoring the VSX-831 via TCP, it is designed as client device for NodeServer https://github.com/TheTheoM/nodeServer.

### Node Inputs:
- vol_up -> Increased volume.
- vol_down -> Decreases volume.
- mute -> Toggles mute.

### Node Outputs:
- vol_abs -> Absolute Volume [0-200]
- vol_decibels -> Volume in Decibels (-82, +20].


## Dependencies
- Go 1.25.1
- github.com/gorilla/websocket v1.5.3
- nhooyr.io/websocket v1.8.17

## Installation
```bash
    git clone https://github.com/TheTheoM/vsxctl
    cd vsxctl
    go mod tidy
```

## Configuration
Set receiver IP, port, and WebSocket server URL in main.go:
```bash
    rcvrIP := "192.168.1.77"
    rcvrPort := 60128
    wsURL := "ws://127.0.0.1:8080"
```

## Build & Run
```bash
    go build -o vsxctl
    ./vsxctl
```

## Function
- Connects to VSX-831 via TCP to read volume and mute state.
- Registers as a device on the Node WebSocket server.
- Sends updates to server widgets (Volume slider, muteState icon).
- Receives input commands from the server to control volume and mute.