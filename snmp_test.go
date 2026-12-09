package main

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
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

func TestCollectorReadsSNMPv1AndHandlesAgentErrors(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}

	const community = "test-read-only"
	const phaseOID = ".1.3.6.1.4.1.318.1"
	const bankOID = ".1.3.6.1.4.1.318.2"
	done := make(chan struct{})
	go func() {
		defer close(done)
		decoder := &gosnmp.GoSNMP{}
		buf := make([]byte, 2048)
		for range 2 {
			n, peer, err := conn.ReadFromUDP(buf)
			if err != nil {
				t.Error(err)
				return
			}
			packet, err := decoder.SnmpDecodePacket(buf[:n])
			if err != nil {
				t.Error(err)
				return
			}
			if packet.Version != gosnmp.Version1 || packet.PDUType != gosnmp.GetRequest || packet.Community != community {
				t.Error("expected an SNMPv1 GET with the configured community")
			}
			if len(packet.Variables) != 1 {
				t.Error("expected a single OID")
				return
			}
			packet.PDUType = gosnmp.GetResponse
			switch packet.Variables[0].Name {
			case phaseOID:
				packet.Variables[0].Type = gosnmp.Integer
				packet.Variables[0].Value = 123
			case bankOID:
				packet.Error = gosnmp.NoSuchName
				packet.ErrorIndex = 1
			default:
				t.Errorf("unexpected OID %q", packet.Variables[0].Name)
			}
			response, err := packet.MarshalMsg()
			if err == nil {
				_, err = conn.WriteToUDP(response, peer)
			}
			if err != nil {
				t.Error(err)
				return
			}
		}
	}()

	collector, err := NewSNMPCollector(SNMPConfig{
		Community: community,
		Port:      uint16(conn.LocalAddr().(*net.UDPAddr).Port),
		Timeout:   250 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	pdu := NewPDU("pdu-test")
	pdu.IPAddress = "127.0.0.1"
	result, err := collector.CollectPDU(context.Background(), pdu, map[string]OIDDefinition{
		"phase_1": {OID: phaseOID, ScaleFactor: 0.1, Unit: "A"},
		"bank_1":  {OID: bankOID, ScaleFactor: 0.1, Unit: "A"},
	})
	<-done
	if err != nil {
		t.Fatal(err)
	}
	phase := result.Readings.Metrics["phase_1"]
	if phase.Status != MetricStatusOk || phase.Value == nil || *phase.Value != 12.3 || phase.Unit != "A" {
		t.Errorf("unexpected phase reading: %+v", phase)
	}
	bank := result.Readings.Metrics["bank_1"]
	if bank.Status != MetricStatusUnavailable || bank.Value != nil {
		t.Errorf("unexpected reading for missing OID: %+v", bank)
	}
}

func TestCollectorInterruptsPendingReadWhenRequestIsCanceled(t *testing.T) {
	agent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	collector, err := NewSNMPCollector(SNMPConfig{
		Community: "test", Port: uint16(agent.LocalAddr().(*net.UDPAddr).Port), Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		pdu := NewPDU("test")
		pdu.IPAddress = "127.0.0.1"
		_, err := collector.CollectPDU(ctx, pdu, map[string]OIDDefinition{
			"phase_1": {OID: ".1.3.6.1.4.1.318.1", Unit: "A"},
		})
		done <- err
	}()

	if err := agent.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := agent.ReadFromUDP(make([]byte, 2048)); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceling the request left the SNMP read blocked")
	}
}
