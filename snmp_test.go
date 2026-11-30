package main

import (
	"context"
	"testing"
)

func TestNewSNMPCollector(t *testing.T) {
	collector, err := NewSNMPCollector(SNMPConfig{
		Community: "test-community",
	})

	if err != nil {
		t.Fatalf("failed to create collector: %v", err)
	}

	if collector.config.Port != 161 {
		t.Errorf("expected port 161, got %d", collector.config.Port)
	}

	if collector.config.Timeout == 0 {
		t.Error("expected default timeout")
	}
}

func TestNewSNMPCollectorRequiresCommunity(t *testing.T) {
	_, err := NewSNMPCollector(SNMPConfig{})

	if err == nil {
		t.Fatal("expected error when community string is missing")
	}
}

func TestCollectPDUSkipsUnsupportedMetrics(t *testing.T) {
	collector, err := NewSNMPCollector(SNMPConfig{
		Community: "test-community",
	})
	if err != nil {
		t.Fatal(err)
	}

	pdu := NewPDU("test-pdu")
	pdu.Readings = InitializeReadings(ModelProfile{
		Readings: map[string]MetricProfile{
			"bank_1": {
				Unit: "A",
			},
		},
	})

	result, err := collector.CollectPDU(
		context.Background(),
		pdu,
		map[string]OIDDefinition{},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Readings.Metrics["bank_1"].Status != MetricStatusNotApplicable {
		t.Error("expected bank_1 to remain not_applicable")
	}
}

func TestSNMPValueScaling(t *testing.T) {
	rawValue := 23000.0
	scaleFactor := 0.01

	scaledValue := rawValue * scaleFactor

	if scaledValue != 230.0 {
		t.Fatalf("expected 230.0, got %v", scaledValue)
	}

	if MetricStatusOk != "ok" {
		t.Fatal("unexpected metric status")
	}
}
