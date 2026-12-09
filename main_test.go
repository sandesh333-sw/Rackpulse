package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type countingInventorySource struct {
	devices []InventoryDevice
	calls   int
}

func (source *countingInventorySource) ListPDUs(ctx context.Context) ([]InventoryDevice, error) {
	source.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return append([]InventoryDevice(nil), source.devices...), nil
}

func testModelConfig() ModelConfig {
	return ModelConfig{
		Models: map[string]ModelProfile{
			"apc-test": {
				MatchManufacturer:  "APC",
				MatchModelPrefixes: []string{"AP9953"},
				Readings: map[string]MetricProfile{
					"input_voltage": {
						OID:  "1.3.6.1.4.1.318.1",
						Unit: "V",
					},
				},
			},
		},
	}
}

func TestPDUHandlersKeepInventoryIndependentOfSNMPAndReuseSnapshot(t *testing.T) {
	source := &countingInventorySource{
		devices: []InventoryDevice{
			{
				Name:         "UPSB/b/COM/02/2L3",
				IPAddress:    "192.0.2.10",
				Manufacturer: "APC",
				Model:        "AP9953 24 Port PDU",
			},
		},
	}
	service := &PDUService{
		source:      source,
		modelConfig: testModelConfig(),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/pdus", service.pdusHandler)
	mux.HandleFunc("GET /api/v1/pdus/{name...}", service.pduHandler)

	emptyDetail := httptest.NewRecorder()
	mux.ServeHTTP(emptyDetail, httptest.NewRequest(http.MethodGet, "/api/v1/pdus/", nil))
	if emptyDetail.Code != http.StatusNotFound || source.calls != 0 {
		t.Fatalf("empty detail returned %d and made %d inventory calls", emptyDetail.Code, source.calls)
	}

	inventoryResponse := httptest.NewRecorder()
	mux.ServeHTTP(
		inventoryResponse,
		httptest.NewRequest(http.MethodGet, "/api/v1/pdus", nil),
	)

	if inventoryResponse.Code != http.StatusOK {
		t.Fatalf("inventory returned HTTP %d", inventoryResponse.Code)
	}
	if inventoryResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("inventory response should not be cached")
	}
	if !strings.Contains(inventoryResponse.Body.String(), "UPSB/b/COM/02/2L3") {
		t.Fatalf("inventory omitted the slash-containing PDU name: %s", inventoryResponse.Body.String())
	}
	if source.calls != 1 {
		t.Fatalf("expected one inventory request, got %d", source.calls)
	}

	encodedPathResponse := httptest.NewRecorder()
	mux.ServeHTTP(
		encodedPathResponse,
		httptest.NewRequest(
			http.MethodGet,
			"/api/v1/pdus/"+url.PathEscape("UPSB/b/COM/02/2L3"),
			nil,
		),
	)
	if encodedPathResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("encoded detail path returned HTTP %d: %s", encodedPathResponse.Code, encodedPathResponse.Body.String())
	}
	if !strings.Contains(encodedPathResponse.Body.String(), "COMMUNITY_STRING") {
		t.Fatalf("expected a clear missing-SNMP-configuration message, got %q", encodedPathResponse.Body.String())
	}
	if source.calls != 1 {
		t.Fatalf("detail request repeated NetBox discovery; got %d inventory requests", source.calls)
	}

	rawPathResponse := httptest.NewRecorder()
	mux.ServeHTTP(
		rawPathResponse,
		httptest.NewRequest(http.MethodGet, "/api/v1/pdus/UPSB/b/COM/02/2L3", nil),
	)
	if rawPathResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("raw detail path returned HTTP %d: %s", rawPathResponse.Code, rawPathResponse.Body.String())
	}
	if source.calls != 1 {
		t.Fatalf("raw detail request repeated inventory discovery; got %d requests", source.calls)
	}
}

func TestPDUDetailReportsMissingNetBoxAddress(t *testing.T) {
	source := &countingInventorySource{
		devices: []InventoryDevice{
			{
				Name:         "pdu-without-primary-ip",
				Manufacturer: "APC",
				Model:        "AP9953",
			},
		},
	}
	service := &PDUService{
		source:        source,
		modelConfig:   testModelConfig(),
		snmpCollector: &SNMPCollector{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/pdus/{name...}", service.pduHandler)

	response := httptest.NewRecorder()
	mux.ServeHTTP(
		response,
		httptest.NewRequest(http.MethodGet, "/api/v1/pdus/pdu-without-primary-ip", nil),
	)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing-IP detail returned HTTP %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "primary IP address in NetBox") {
		t.Fatalf("expected a clear missing-IP message, got %q", response.Body.String())
	}
	if source.calls != 1 {
		t.Fatalf("expected one inventory request, got %d", source.calls)
	}
}

func TestPDUDetailStopsAfterOneUnansweredDatagram(t *testing.T) {
	agent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	collector, err := NewSNMPCollector(SNMPConfig{
		Community: "test", Port: uint16(agent.LocalAddr().(*net.UDPAddr).Port), Timeout: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	models := testModelConfig()
	models.Models["apc-test"].Readings["phase_1"] = MetricProfile{OID: "1.3.6.1.4.1.318.2", Unit: "A"}
	service := &PDUService{
		inventoryLoaded: true,
		inventory:       []PDU{{Name: "pdu-test", IPAddress: "127.0.0.1", Manufacturer: "APC", Model: "AP9953"}},
		modelConfig:     models, snmpCollector: collector,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/pdus/{name...}", service.pduHandler)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/pdus/pdu-test", nil))
	if response.Code != http.StatusGatewayTimeout || !strings.Contains(response.Body.String(), "did not respond") {
		t.Fatalf("unexpected timeout response: %d %s", response.Code, response.Body.String())
	}

	if err := agent.SetReadDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	if _, _, err := agent.ReadFromUDP(buf); err != nil {
		t.Fatalf("expected one SNMP request: %v", err)
	}
	_, _, err = agent.ReadFromUDP(buf)
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected no retry or second OID request, read error: %v", err)
	}
}
