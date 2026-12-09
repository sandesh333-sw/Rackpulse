package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNetBoxListPDUs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		if r.Header.Get("Authorization") != "Token test-token" {
			t.Errorf("incorrect authorization header")
		}

		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("expected JSON Accept header")
		}

		if r.URL.Path != "/api/dcim/devices/" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		if r.URL.Query().Get("role") != "pdu" {
			t.Errorf("expected role=pdu, got %q", r.URL.Query().Get("role"))
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		_, _ = w.Write([]byte(`{
			"count": 1,
			"next": null,
			"previous": null,
			"results": [
				{
					"name": "pdu389",
					"device_type": {
						"manufacturer": {"name": "APC"},
						"model": "AP8953"
					},
					"role": {"name": "PDU", "slug": "pdu"},
					"tenant": {"name": "Tier1"},
					"location": {"name": "Row 7"},
					"rack": {"name": "160"},
					"primary_ip4": {"address": "192.0.2.10/24"}
				}
			]
		}`))
	}))
	defer server.Close()

	inventory, err := NewNetBoxInventory(NetBoxConfig{
		BaseURL:     server.URL,
		Token:       "test-token",
		PDURoleSlug: "pdu",
	})
	if err != nil {
		t.Fatalf("failed to create NetBox inventory: %v", err)
	}

	devices, err := inventory.ListPDUs(context.Background())
	if err != nil {
		t.Fatalf("failed to list PDUs: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("expected 1 device, got %d", len(devices))
	}

	device := devices[0]

	if device.Name != "pdu389" {
		t.Errorf("expected name pdu389, got %q", device.Name)
	}

	if device.Manufacturer != "APC" {
		t.Errorf("expected manufacturer APC, got %q", device.Manufacturer)
	}

	if device.Model != "AP8953" {
		t.Errorf("expected model AP8953, got %q", device.Model)
	}

	if device.IPAddress != "192.0.2.10" {
		t.Errorf("expected IP 192.0.2.10, got %q", device.IPAddress)
	}

	if device.RackNumber != "160" {
		t.Errorf("expected rack 160, got %q", device.RackNumber)
	}

	if device.Location != "Row 7" {
		t.Errorf("expected location Row 7, got %q", device.Location)
	}

	if device.Tenant != "Tier1" {
		t.Errorf("expected tenant Tier1, got %q", device.Tenant)
	}
}

func TestNetBoxPagination(t *testing.T) {
	var server *httptest.Server
	pageRequests := 0

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageRequests++
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`{
				"count": 2,
				"next": null,
				"previous": null,
				"results": [{
					"name": "pdu002",
					"primary_ip4": {"address": "192.0.2.2/24"},
					"device_type": {
						"manufacturer": {"name": "Eaton"},
						"model": "Eaton-24-Port"
					},
					"role": {"name": "PDU", "slug": "pdu"}
				}]
			}`))
			return
		}

		_, _ = w.Write([]byte(`{
			"count": 2,
			"next": "` + server.URL + `/api/dcim/devices/?page=2",
			"previous": null,
			"results": [{
				"name": "pdu001",
				"primary_ip4": {"address": "192.0.2.1/24"},
				"device_type": {
					"manufacturer": {"name": "APC"},
					"model": "AP8953"
				},
				"role": {"name": "PDU", "slug": "pdu"}
			}]
		}`))
	}))
	defer server.Close()

	inventory, err := NewNetBoxInventory(NetBoxConfig{
		BaseURL: server.URL,
		Token:   "test-token",
	})
	if err != nil {
		t.Fatal(err)
	}

	devices, err := inventory.ListPDUs(context.Background())
	if err != nil {
		t.Fatalf("pagination failed: %v", err)
	}

	if len(devices) != 2 {
		t.Fatalf("expected 2 devices, got %d", len(devices))
	}

	if pageRequests != 2 {
		t.Errorf("expected 2 page requests, got %d", pageRequests)
	}
}

func TestNetBoxListPDUsKeepsRecordsWithoutUsableAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[
			{"name":null,"display":"pdu01.example.test","role":{"slug":"pdu"},
			 "primary_ip":{"display":"192.0.2.10/24"},
			 "device_type":{"manufacturer":{"display":"APC"},"model":"AP9953"}},
			{"name":"pdu02","role":{"slug":"pdu"},"primary_ip":{"address":"2001:db8::2/64"},
			 "primary_ip4":{"address":"192.0.2.2/24"}},
			{"name":"pdu03","role":{"slug":"pdu"},"primary_ip":{"display":"unknown"},
			 "primary_ip4":{"address":"192.0.2.3"}},
			{"id":104,"name":null,"display":"  ","role":{"slug":"pdu"},"primary_ip":{"address":"192.0.2.4"}},
			{"name":"pdu05","role":{"slug":"pdu"},"primary_ip":null,"primary_ip4":null},
			{"name":"pdu06","role":{"slug":"pdu"},"primary_ip":{"display":"not an IP"}}
		]}`))
	}))
	defer server.Close()

	inventory, err := NewNetBoxInventory(NetBoxConfig{BaseURL: server.URL, Token: "test", PDURoleSlug: "pdu"})
	if err != nil {
		t.Fatal(err)
	}
	devices, err := inventory.ListPDUs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 6 {
		t.Fatalf("expected all six inventory records, got %+v", devices)
	}
	if devices[0].Name != "pdu01.example.test" || devices[0].Manufacturer != "APC" || devices[0].IPAddress != "192.0.2.10" {
		t.Errorf("display-only record decoded incorrectly: %+v", devices[0])
	}
	if devices[3].Name != "NetBox device #104" || devices[4].IPAddress != "" || devices[5].IPAddress != "" {
		t.Errorf("unexpected records with incomplete metadata: %+v", devices[3:])
	}
	if devices[1].IPAddress != "2001:db8::2" || devices[2].IPAddress != "192.0.2.3" {
		t.Errorf("unexpected primary addresses: %+v", devices[1:])
	}
}

func TestProductionInventoryIncludesEveryR89PDU(t *testing.T) {
	const managed = "PDU101.pscs.internal"
	const reported = "pdu1-920.uksrc.rl.ac.uk"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("site") != "r89" || query.Has("status") || query.Get("role") != "pdu" {
			t.Errorf("unexpected inventory request: %s", r.URL.RawQuery)
		}
		// Return out-of-scope records too, as if a server-side filter was ignored.
		var devices []map[string]any
		for _, record := range []struct{ display, name, site, status, role string }{
			{managed, "pdu101", "r89", "active", "pdu"},
			{reported, reported, "r89", "active", "pdu"},
			{"pdu102.pscs.internal", "pdu102", "r89", "offline", "pdu"},
			{"pdu103.pscs.internal", "pdu103", "another-site", "active", "pdu"},
			{"pdu104.pscs.internal", "pdu104", "r89", "active", "server"},
			{"router.pscs.internal", "pdu105.pscs.internal", "r89", "active", "pdu"},
			{"pdu106.pscs.internal.invalid", "pdu106", "r89", "active", "pdu"},
		} {
			devices = append(devices, map[string]any{
				"display": record.display, "name": record.name,
				"site":        map[string]string{"slug": record.site},
				"status":      map[string]string{"value": record.status},
				"role":        map[string]string{"slug": record.role},
				"primary_ip":  map[string]string{"display": "127.0.0.1/32"},
				"device_type": map[string]any{"manufacturer": map[string]string{"name": "APC"}, "model": "AP9953"},
			})
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"results": devices}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	t.Setenv("NETBOX_URL", server.URL)
	t.Setenv("NETBOX_API_KEY", "test")
	t.Setenv("COMMUNITY_STRING", "")

	service, err := newPDUService()
	if err != nil {
		t.Fatal(err)
	}
	pdus, err := service.loadInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{managed, reported, "pdu102.pscs.internal", "router.pscs.internal", "pdu106.pscs.internal.invalid"}
	if len(pdus) != len(want) {
		t.Fatalf("expected %d R89 PDUs, got %+v", len(want), pdus)
	}
	for i, name := range want {
		if pdus[i].Name != name {
			t.Errorf("device %d: got %q, want %q", i, pdus[i].Name, name)
		}
	}
	if _, found, err := service.loadPDU(context.Background(), reported); !found || !errors.Is(err, errSNMPNotConfigured) {
		t.Errorf("expected the R89 device to reach the collector configuration check, found=%v, err=%v", found, err)
	}
	if _, found, err := service.loadPDU(context.Background(), "pdu103.pscs.internal"); found || err != nil {
		t.Errorf("out-of-site detail found=%v, err=%v", found, err)
	}
}
