package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

var errSNMPTimeout = errors.New("PDU did not respond to the SNMP request before the timeout")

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
		Version:   gosnmp.Version1,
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
	conn := client.Conn
	defer conn.Close()
	// A canceled dashboard request should interrupt the pending UDP read.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	packet, err := client.Get([]string{oid})
	if ctxErr := ctx.Err(); ctxErr != nil {
		return gosnmp.SnmpPDU{}, ctxErr
	}
	if err != nil {
		return gosnmp.SnmpPDU{}, fmt.Errorf("SNMP GET failed: %w", err)
	}

	if packet.Error != gosnmp.NoError {
		return gosnmp.SnmpPDU{}, fmt.Errorf("SNMP agent returned %s", packet.Error)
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
			if ctxErr := ctx.Err(); ctxErr != nil {
				return pdu, ctxErr
			}
			if errors.Is(err, gosnmp.ErrMaxRetriesExceeded) {
				return pdu, errSNMPTimeout
			}
			var netErr net.Error
			if errors.As(err, &netErr) {
				if netErr.Timeout() {
					return pdu, errSNMPTimeout
				}
				return pdu, err
			}
			log.Printf("SNMP GET failed for PDU %q target %q:%d metric %q OID %s: %v", pdu.Name, pdu.IPAddress, collector.config.Port, name, definition.OID, err)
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
			log.Printf("SNMP value parse failed for PDU %q metric %q: %v", pdu.Name, name, err)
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
