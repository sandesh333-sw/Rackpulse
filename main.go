package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/joho/godotenv"
)

var (
	errPDUAddressMissing = errors.New("PDU has no usable primary IP address in NetBox")
	errSNMPNotConfigured = errors.New("SNMP collection is not configured; set COMMUNITY_STRING in .env")
)

type PDUService struct {
	source        InventorySource
	modelConfig   ModelConfig
	snmpCollector *SNMPCollector
	synthetic     bool

	inventoryMu     sync.RWMutex
	inventory       []PDU
	inventoryLoaded bool
}

func newPDUService() (*PDUService, error) {
	modelConfig, err := LoadModelConfig("config/pdu_models.toml")
	if err != nil {
		return nil, fmt.Errorf("load model profiles: %w", err)
	}

	if err := modelConfig.Validate(); err != nil {
		return nil, fmt.Errorf("validate model profiles: %w", err)
	}

	netboxURL := os.Getenv("NETBOX_URL")
	netboxToken := os.Getenv("NETBOX_API_KEY")

	// Keep the dashboard working with demo data until
	// NetBox credentials have been configured.
	if netboxURL == "" && netboxToken == "" {
		log.Println("NetBox not configured; using synthetic inventory")

		return &PDUService{
			modelConfig: modelConfig,
			synthetic:   true,
		}, nil
	}

	if netboxURL == "" || netboxToken == "" {
		return nil, fmt.Errorf(
			"both NETBOX_URL and NETBOX_API_KEY must be configured",
		)
	}

	community := os.Getenv("COMMUNITY_STRING")
	inventory, err := NewNetBoxInventory(NetBoxConfig{
		BaseURL:     netboxURL,
		Token:       netboxToken,
		PDURoleSlug: "pdu",
		PDUSiteSlug: "r89",
	})
	if err != nil {
		return nil, fmt.Errorf("configure NetBox inventory: %w", err)
	}

	var collector *SNMPCollector
	if community != "" {
		collector, err = NewSNMPCollector(SNMPConfig{
			Community: community,
		})
		if err != nil {
			return nil, fmt.Errorf("configure SNMP collector: %w", err)
		}
		log.Println("NetBox inventory and SNMP collector configured")
	} else {
		log.Println("NetBox inventory configured; SNMP collection is unavailable")
	}

	return &PDUService{
		source:        inventory,
		modelConfig:   modelConfig,
		snmpCollector: collector,
	}, nil
}

func (service *PDUService) loadInventory(ctx context.Context) ([]PDU, error) {
	var pdus []PDU

	if service.synthetic {
		pdus = samplePDUs()
	} else {
		var err error
		pdus, err = DiscoverPDUs(ctx, service.source, service.modelConfig)
		if err != nil {
			return nil, err
		}
	}

	service.inventoryMu.Lock()
	service.inventory = clonePDUs(pdus)
	service.inventoryLoaded = true
	service.inventoryMu.Unlock()

	return clonePDUs(pdus), nil
}

func (service *PDUService) cachedPDU(name string) (PDU, bool, bool) {
	service.inventoryMu.RLock()
	defer service.inventoryMu.RUnlock()

	if !service.inventoryLoaded {
		return PDU{}, false, false
	}

	for _, pdu := range service.inventory {
		if pdu.Name == name {
			return clonePDU(pdu), true, true
		}
	}

	return PDU{}, false, true
}

func (service *PDUService) loadPDU(ctx context.Context, name string) (PDU, bool, error) {
	if strings.TrimSpace(name) == "" {
		return PDU{}, false, nil
	}
	pdu, found, loaded := service.cachedPDU(name)
	if !loaded {
		if _, err := service.loadInventory(ctx); err != nil {
			return PDU{}, false, err
		}
		pdu, found, _ = service.cachedPDU(name)
	}

	if !found || service.synthetic {
		return pdu, found, nil
	}

	definitions, matched := service.modelConfig.ResolveOIDs(
		pdu.Manufacturer,
		pdu.Model,
	)
	if !matched || len(definitions) == 0 {
		return pdu, true, nil
	}

	if strings.TrimSpace(pdu.IPAddress) == "" {
		return pdu, true, errPDUAddressMissing
	}
	if service.snmpCollector == nil {
		return pdu, true, errSNMPNotConfigured
	}

	collected, err := service.snmpCollector.CollectPDU(ctx, pdu, definitions)
	return collected, true, err
}

func clonePDU(pdu PDU) PDU {
	if pdu.Readings.Metrics == nil {
		return pdu
	}

	metrics := make(map[string]MetricReading, len(pdu.Readings.Metrics))
	for name, reading := range pdu.Readings.Metrics {
		if reading.Value != nil {
			value := *reading.Value
			reading.Value = &value
		}
		metrics[name] = reading
	}
	pdu.Readings.Metrics = metrics

	return pdu
}

func clonePDUs(pdus []PDU) []PDU {
	cloned := make([]PDU, len(pdus))
	for i, pdu := range pdus {
		cloned[i] = clonePDU(pdu)
	}
	return cloned
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found; using system environment")
	}

	service, err := newPDUService()
	if err != nil {
		log.Fatalf("Failed to initialise RackPulse: %v", err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", healthHandler)
	mux.HandleFunc("GET /api/v1/pdus", service.pdusHandler)
	mux.HandleFunc("GET /api/v1/pdus/{name...}", service.pduHandler)
	mux.Handle("GET /", http.FileServer(http.Dir("web")))

	addr := "127.0.0.1:8080"
	log.Printf("RackPulse listening on http://%s", addr)

	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintln(w, `{"status":"ok"}`)
}

func (service *PDUService) pdusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	pdus, err := service.loadInventory(r.Context())
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("Failed to load PDU inventory: %v", err)
		http.Error(w, "Failed to load PDU inventory", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(pdus); err != nil {
		log.Printf("Failed to encode PDU data: %v", err)
	}
}

func (service *PDUService) pduHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	name := r.PathValue("name")
	pdu, found, err := service.loadPDU(r.Context(), name)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("Failed to load readings for PDU %q: %v", name, err)
		status := http.StatusBadGateway
		if errors.Is(err, errPDUAddressMissing) {
			status = http.StatusUnprocessableEntity
		} else if errors.Is(err, errSNMPNotConfigured) {
			status = http.StatusServiceUnavailable
		} else if errors.Is(err, errSNMPTimeout) {
			status = http.StatusGatewayTimeout
		}
		http.Error(w, err.Error(), status)
		return
	}

	if !found {
		http.Error(w, "PDU not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(pdu); err != nil {
		log.Printf("Failed to encode PDU: %v", err)
	}
}
