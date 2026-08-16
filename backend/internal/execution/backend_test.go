package execution

import (
	"context"
	"fmt"
	"testing"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

func BenchmarkDemoExecute100K(b *testing.B) {
	devices := make([]model.Device, 100000)
	for i := range devices {
		devices[i] = model.Device{ID: fmt.Sprintf("dev-%06d", i), Name: fmt.Sprintf("edge-%06d", i), Platform: "cisco_iosxe", Role: "edge", Site: "dfw", Status: "active", OSVersion: "17.9.5"}
	}
	request := Request{APIVersion: "v1", RequestID: "benchmark", RunID: "benchmark", Mode: "emulated", Devices: devices, Commands: []string{"show version"}, Concurrency: 1000}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		results, err := (Demo{}).Execute(context.Background(), request)
		if err != nil || len(results) != 100000 {
			b.Fatal(err, len(results))
		}
	}
}
