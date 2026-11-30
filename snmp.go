package main

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/gosnmp/gosnmp"
	"strconv"
	"strings"
)

type SNMPConfig struct {
	Community string
	Port      uint16
	Timeout   time.Duration
	Retries   int
}

type SNMPCollector struct {
	config SNMPConfig
}

func NewSNMPCollector(config SNMPConfig) (*SNMPCollector, error) {
	if config.Community == "" {
		return nil, fmt.Errorf("SNMP community string is required")
	}

	if config.Port == 0 {
		config.Port = 161
	}

	if config.Timeout == 0 {
		config.Timeout = 3 * time.Second
	}

	if config.Retries == 0 {
		config.Retries = 1
	}

	return &SNMPCollector{
		config: config,
	}, nil
}

func (collector *SNMPCollector) Get(
	ctx context.Context,
	address string,
	oid string,
) (gosnmp.SnmpPDU, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}

	client := &gosnmp.GoSNMP{
		Target:    host,
		Port:      collector.config.Port,
		Community: collector.config.Community,
		Version:   gosnmp.Version2c,
		Timeout:   collector.config.Timeout,
		Retries:   collector.config.Retries,
		Context:   ctx,
	}

	if err := ctx.Err(); err != nil {
		return gosnmp.SnmpPDU{}, err
	}

	if err := client.Connect(); err != nil {
		return gosnmp.SnmpPDU{}, fmt.Errorf("connect to SNMP device: %w", err)
	}
	defer client.Conn.Close()

	packet, err := client.Get([]string{oid})
	if err != nil {
		return gosnmp.SnmpPDU{}, fmt.Errorf("SNMP GET failed: %w", err)
	}

	if len(packet.Variables) != 1 {
		return gosnmp.SnmpPDU{}, fmt.Errorf(
			"expected one SNMP variable, got %d",
			len(packet.Variables),
		)
	}

	return packet.Variables[0], nil
}

func (collector *SNMPCollector) CollectPDU(
	ctx context.Context,
	pdu PDU,
	definitions map[string]OIDDefinition,
) (PDU, error) {
	if pdu.Readings.Metrics == nil {
		pdu.Readings.Metrics = make(map[string]MetricReading)
	}

	for name, definition := range definitions {
		if err := ctx.Err(); err != nil {
			return pdu, err
		}

		result, err := collector.Get(ctx, pdu.IPAddress, definition.OID)
		if err != nil {
			pdu.Readings.Metrics[name] = MetricReading{
				Unit:   definition.Unit,
				Status: MetricStatusUnavailable,
			}
			continue
		}

		var rawValue string

		switch value := result.Value.(type) {
		case []byte:
			rawValue = string(value)
		default:
			rawValue = fmt.Sprint(value)
		}

		value, err := strconv.ParseFloat(strings.TrimSpace(rawValue), 64)
		if err != nil {
			pdu.Readings.Metrics[name] = MetricReading{
				Unit:   definition.Unit,
				Status: MetricStatusUnavailable,
			}
			continue
		}

		scaledValue := value * definition.ScaleFactor

		pdu.Readings.Metrics[name] = MetricReading{
			Value:  &scaledValue,
			Unit:   definition.Unit,
			Status: MetricStatusOk,
		}
	}

	return pdu, nil
}
