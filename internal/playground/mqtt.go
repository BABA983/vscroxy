package playground

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

// MQTT topics of the playground broker.
const (
	mqttTemperature  = "playground/sensors/temperature"
	mqttHumidity     = "playground/sensors/humidity"
	mqttEchoRequest  = "playground/echo/request"
	mqttEchoResponse = "playground/echo/response"
)

// startMQTT runs an open MQTT 3.1.1 and 5 broker on a free loopback port. A
// sensor publishes retained readings every two seconds, and whatever arrives
// on playground/echo/request is published again on playground/echo/response,
// or on its MQTT 5 response topic, with its correlation data.
func startMQTT(ctx context.Context) (string, func(), error) {
	server := mqtt.New(&mqtt.Options{InlineClient: true, Logger: slog.New(slog.DiscardHandler)})
	if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
		return "", nil, err
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	if err := server.AddListener(tcp); err != nil {
		return "", nil, err
	}
	if err := server.Serve(); err != nil {
		_ = server.Close()
		return "", nil, err
	}
	err := server.Subscribe(mqttEchoRequest, 1, func(cl *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
		topic := mqttEchoResponse
		if t := pk.Properties.ResponseTopic; t != "" && t != mqttEchoRequest && mqtt.IsValidFilter(t, true) {
			topic = t
		}
		out := packets.Packet{
			FixedHeader: packets.FixedHeader{Type: packets.Publish, Qos: pk.FixedHeader.Qos},
			TopicName:   topic,
			Payload:     pk.Payload,
			PacketID:    uint16(pk.FixedHeader.Qos),
		}
		out.Properties.CorrelationData = pk.Properties.CorrelationData
		out.Properties.ContentType = pk.Properties.ContentType
		out.Properties.PayloadFormat, out.Properties.PayloadFormatFlag = pk.Properties.PayloadFormat, pk.Properties.PayloadFormatFlag
		_ = server.InjectPacket(cl, out)
	})
	if err != nil {
		_ = server.Close()
		return "", nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		celsius, percent := 21.5, 45.0
		for {
			at := time.Now().UTC().Format(time.RFC3339)
			celsius = min(max(celsius+rand.Float64()-0.5, 15), 30)
			percent = min(max(percent+2*rand.Float64()-1, 20), 80)
			temperature, _ := json.Marshal(map[string]any{"celsius": float64(int(celsius*10)) / 10, "at": at})
			humidity, _ := json.Marshal(map[string]any{"percent": float64(int(percent*10)) / 10, "at": at})
			_ = server.Publish(mqttTemperature, temperature, true, 0)
			_ = server.Publish(mqttHumidity, humidity, true, 0)
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	})
	return tcp.Address(), func() {
		cancel()
		wg.Wait()
		// Closing a listener while a client detaches can deadlock in mochi
		// (its clients lock is taken twice); stop the clients and wait for
		// them first, as internal/request's broker tests do.
		for _, client := range server.Clients.GetAll() {
			if !client.Net.Inline {
				client.Stop(nil)
			}
		}
		server.Listeners.ClientsWg.Wait()
		_ = server.Close()
	}, nil
}
