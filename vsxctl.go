package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Volume struct {
	Abs      uint8   `json:"abs"`
	Decibels float32 `json:"decibels"`
}

type Widget struct {
	WidgetName string            `json:"widgetName"`
	WidgetType string            `json:"widgetType"`
	Value      interface{}       `json:"value"`
	Values     []string          `json:"values,omitempty"`
	Style      map[string]string `json:"style,omitempty"`
}

type RegistrationMessage struct {
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	IsNode      bool     `json:"isNode"`
	InputNames  []string `json:"inputNames"`
	OutputNames []string `json:"outputNames"`
	DeviceInfo  string   `json:"deviceInfo"`
	Widgets     []Widget `json:"widgets"`
}

type UpdateWidgetMessage struct {
	Type       string      `json:"type"`
	WidgetName string      `json:"widgetName"`
	KeyPair    interface{} `json:"keyPair"`
}

type OutputMessage struct {
	Type    string                 `json:"type"`
	Outputs map[string]interface{} `json:"outputs"`
}

func getRcvrVolume(received string) (Volume, error) {
	if len(received) < 2 {
		return Volume{}, fmt.Errorf("payload too short")
	}
	hexpart := received[len(received)-2:]
	bts, err := hex.DecodeString(hexpart)
	if err != nil || len(bts) == 0 {
		return Volume{}, fmt.Errorf("invalid hex: %v", err)
	}
	v := bts[0]
	db := (float32(v) - 164.0) / 2.0
	return Volume{Abs: v, Decibels: db}, nil
}

func getRcvrMute(received string) bool {
	if len(received) < 2 {
		return false
	}
	last := received[len(received)-2:]
	return last == "01"
}

func getData(buf []byte) string {
	if len(buf) < 16 {
		return ""
	}
	headerSize := int(binary.BigEndian.Uint32(buf[4:8]))
	messageSize := int(binary.BigEndian.Uint32(buf[8:12]))
	if headerSize+messageSize > len(buf) {
		messageSize = len(buf) - headerSize
	}
	payload := buf[headerSize : headerSize+messageSize]
	if len(payload) >= 3 {
		payload = payload[:len(payload)-3]
	}
	return string(payload)
}

func buildISCPPacket(cmd string) []byte {
	data := []byte(cmd + "\n")
	head := make([]byte, 4)
	binary.BigEndian.PutUint32(head, 16)
	msgLen := make([]byte, 4)
	binary.BigEndian.PutUint32(msgLen, uint32(len(data)))

	packet := make([]byte, 0, 16+len(data))
	packet = append(packet, []byte("ISCP")...)
	packet = append(packet, head...)
	packet = append(packet, msgLen...)
	packet = append(packet, []byte{1, 0, 0, 0}...)
	packet = append(packet, data...)
	return packet
}

func sendCmd(conn net.Conn, cmd string) error {
	packet := buildISCPPacket(cmd)
	_, err := conn.Write(packet)
	return err
}

type WSClient struct {
	Conn *websocket.Conn
	Mu   sync.Mutex
}

func (w *WSClient) SendJSON(v interface{}) error {
	w.Mu.Lock()
	defer w.Mu.Unlock()
	return w.Conn.WriteJSON(v)
}

func main() {
	rcvrIP := "192.168.1.77"
	rcvrPort := 60128
	wsURL := "ws://127.0.0.1:8080"

	for {
		addr := net.JoinHostPort(rcvrIP, strconv.Itoa(rcvrPort))
		tcpConn, err := net.Dial("tcp", addr)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}

		wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			_ = tcpConn.Close()
			time.Sleep(5 * time.Second)
			continue
		}

		wsClient := WSClient{Conn: wsConn}

		widgets := []Widget{
			{
				WidgetName: "Volume",
				WidgetType: "slider",
				Value:      0,
				Values:     []string{"0", "200"},
			},
			{
				WidgetName: "muteState",
				WidgetType: "displayIcon",
				Value:      "Mute",
				Style:      map[string]string{"color": "gray"},
			},
		}

		reg := RegistrationMessage{
			Type:        "registerDevice",
			Name:        "VSX Control",
			IsNode:      true,
			InputNames:  []string{"vol_up", "vol_down", "mute"},
			OutputNames: []string{"vol_abs", "vol_decibels"},
			DeviceInfo:  "A Go client for monitoring the VSX-831",
			Widgets:     widgets,
		}
		_ = wsClient.SendJSON(reg)

		cmdCh := make(chan string, 100)
		done := make(chan struct{})

		go func() {
			defer close(done)
			for {
				var msg map[string]json.RawMessage
				if err := wsClient.Conn.ReadJSON(&msg); err != nil {
					log.Printf("Websocket read error: %v", err)
					return
				}
				log.Printf("WS Received raw message: %s", msg)

				var t string
				if v, ok := msg["type"]; ok {
					_ = json.Unmarshal(v, &t)
				}

				switch t {
				case "sendInputs":
					var payload struct {
						Inputs map[string]bool `json:"inputs"`
					}
					raw, _ := json.Marshal(msg)
					_ = json.Unmarshal(raw, &payload)
					for k, v := range payload.Inputs {
						if !v {
							continue
						}
						switch k {
						case "vol_up":
							cmdCh <- "!1MVLUP"
						case "vol_down":
							cmdCh <- "!1MVLDOWN"
						case "mute":
							cmdCh <- "!1AMTTG"
						}
					}
				case "updateIO":
					var payload struct {
						EditIOData map[string]json.RawMessage `json:"editIOData"`
					}
					raw, _ := json.Marshal(msg)
					_ = json.Unmarshal(raw, &payload)
					for k, v := range payload.EditIOData {
						if k == "Volume" {
							var s string
							_ = json.Unmarshal(v, &s)
							var iv int
							if _, err := fmt.Sscanf(s, "%d", &iv); err == nil {
								hexStr := fmt.Sprintf("%02x", iv)
								cmdCh <- fmt.Sprintf("!1MVL%s", hexStr)
							}
						} else if k == "muteState" {
							cmdCh <- "!1AMTTG"
						}
					}
				}
			}
		}()

		go func() {
			for cmd := range cmdCh {
				_ = sendCmd(tcpConn, cmd)
			}
		}()

		go func() {
			buf := make([]byte, 1024)
			current := Volume{}
			for {
				n, err := tcpConn.Read(buf)
				if err != nil {
					return
				}
				if n < 16 {
					continue
				}

				msg := getData(buf[:n])
				if len(msg) == 0 {
					continue
				}

				log.Printf("Received data: %s", msg)

				if len(msg) >= 5 {
					switch msg[2:5] {
					case "MVL":
						v, err := getRcvrVolume(msg)
						if err == nil {
							current = v
							update := UpdateWidgetMessage{
								Type:       "updateWidgetsKeyPair",
								WidgetName: "Volume",
								KeyPair:    map[string]string{"value": fmt.Sprintf("%d", current.Abs)},
							}
							_ = wsClient.SendJSON(update)
						}
					case "AMT":
						muted := getRcvrMute(msg)
						style := map[string]string{"color": "gray", "filter": "none"}
						if muted {
							style = map[string]string{"color": "red", "filter": "drop-Shadow(0px 0px 5px red)"}
						}
						update := UpdateWidgetMessage{
							Type:       "updateWidgetsKeyPair",
							WidgetName: "muteState",
							KeyPair:    map[string]interface{}{"style": style},
						}
						_ = wsClient.SendJSON(update)
					}
				}

				outMsg := OutputMessage{
					Type: "sendOutputs",
					Outputs: map[string]interface{}{
						"vol_abs":      current.Abs,
						"vol_decibels": current.Decibels,
					},
				}
				_ = wsClient.SendJSON(outMsg)
			}
		}()

		<-done
		_ = wsClient.Conn.Close()
		_ = tcpConn.Close()
		time.Sleep(3 * time.Second)
	}
}
