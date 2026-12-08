package checker

import (
	"strings"
	"testing"

	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/model"
)

func TestBuildSingBoxOutboundRejectsUnsupportedTransport(t *testing.T) {
	node := model.NodeInfo{Protocol: "vless", UUID: "00000000-0000-0000-0000-000000000001", Host: "example.com", Port: "443", Network: "xhttp"}
	_, err := BuildSingBoxOutbound(node, "test")
	if err == nil || !strings.Contains(err.Error(), "unsupported vless transport") {
		t.Fatalf("expected explicit unsupported transport error, got %v", err)
	}
}
