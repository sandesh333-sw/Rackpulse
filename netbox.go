package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type NetBoxConfig struct {
	BaseURL     string
	Token       string
	PDURoleSlug string
	PDUSiteSlug string
	PDUStatus   string
}

type NetBoxInventory struct {
	config NetBoxConfig
	client *http.Client
}

func NewNetBoxInventory(config NetBoxConfig) (*NetBoxInventory, error) {
	config.BaseURL = strings.TrimRight(config.BaseURL, "/")

	if config.BaseURL == "" {
		return nil, fmt.Errorf("NetBox base URL is required")
	}

	if config.Token == "" {
		return nil, fmt.Errorf("NetBox API token is required")
	}

	_, err := url.ParseRequestURI(config.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid NetBox base URL: %w", err)
	}

	return &NetBoxInventory{
		config: config,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}, nil
}

type netBoxLabel struct {
	Name    string `json:"name"`
	Display string `json:"display"`
}

func (label netBoxLabel) text() string {
	if name := strings.TrimSpace(label.Name); name != "" {
		return name
	}
	return strings.TrimSpace(label.Display)
}

type netBoxIP struct {
	Address string `json:"address"`
	Display string `json:"display"`
}

func (ip *netBoxIP) host() string {
	if ip == nil {
		return ""
	}
	for _, value := range []string{ip.Address, ip.Display} {
		value = strings.TrimSpace(value)
		if addr, err := netip.ParseAddr(value); err == nil {
			return addr.String()
		}
		if prefix, err := netip.ParsePrefix(value); err == nil {
			return prefix.Addr().String()
		}
	}
	return ""
}

type netBoxDevice struct {
	netBoxLabel
	ID         int `json:"id"`
	DeviceType struct {
		Manufacturer netBoxLabel `json:"manufacturer"`
		Model        string      `json:"model"`
	} `json:"device_type"`

	Role struct {
		netBoxLabel
		Slug string `json:"slug"`
	} `json:"role"`

	Site struct {
		Slug string `json:"slug"`
	} `json:"site"`
	Status struct {
		Value string `json:"value"`
	} `json:"status"`

	Tenant     netBoxLabel `json:"tenant"`
	Location   netBoxLabel `json:"location"`
	Rack       netBoxLabel `json:"rack"`
	PrimaryIP  *netBoxIP   `json:"primary_ip"`
	PrimaryIP4 *netBoxIP   `json:"primary_ip4"`
}

type netBoxResponse struct {
	Count    int            `json:"count"`
	Next     *string        `json:"next"`
	Previous *string        `json:"previous"`
	Results  []netBoxDevice `json:"results"`
}

func (inventory *NetBoxInventory) get(ctx context.Context, endpoint string) (*netBoxResponse, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("create NetBox request: %w", err)
	}

	request.Header.Set("Authorization", "Token "+inventory.config.Token)
	request.Header.Set("Accept", "application/json")

	response, err := inventory.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request NetBox API: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NetBox returned HTTP %d", response.StatusCode)
	}

	var result netBoxResponse

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode NetBox response: %w", err)
	}

	return &result, nil
}

func (inventory *NetBoxInventory) ListPDUs(ctx context.Context) ([]InventoryDevice, error) {
	config := inventory.config
	query := url.Values{}
	query.Set("limit", "1000")

	if config.PDURoleSlug != "" {
		query.Set("role", config.PDURoleSlug)
	}

	if config.PDUSiteSlug != "" {
		query.Set("site", config.PDUSiteSlug)
	}

	if config.PDUStatus != "" {
		query.Set("status", config.PDUStatus)
	}

	endpoint := config.BaseURL +
		"/api/dcim/devices/?" + query.Encode()

	devices := make([]InventoryDevice, 0)

	for endpoint != "" {
		result, err := inventory.get(ctx, endpoint)
		if err != nil {
			return nil, err
		}

		for _, device := range result.Results {
			if config.PDURoleSlug != "" && device.Role.Slug != config.PDURoleSlug {
				continue
			}
			if config.PDUSiteSlug != "" && device.Site.Slug != config.PDUSiteSlug {
				continue
			}
			if config.PDUStatus != "" && device.Status.Value != config.PDUStatus {
				continue
			}

			name := strings.TrimSpace(device.Display)
			if name == "" {
				name = strings.TrimSpace(device.Name)
			}
			if name == "" {
				name = fmt.Sprintf("NetBox device #%d", device.ID)
			}
			ipAddress := device.PrimaryIP.host()
			if ipAddress == "" {
				ipAddress = device.PrimaryIP4.host()
			}

			devices = append(devices, InventoryDevice{
				Name:         name,
				IPAddress:    ipAddress,
				RackNumber:   device.Rack.text(),
				Location:     device.Location.text(),
				Role:         device.Role.text(),
				Tenant:       device.Tenant.text(),
				Manufacturer: device.DeviceType.Manufacturer.text(),
				Model:        device.DeviceType.Model,
			})
		}

		if result.Next == nil {
			break
		}

		nextURL, err := url.Parse(*result.Next)
		if err != nil {
			return nil, fmt.Errorf("invalid NetBox pagination URL: %w", err)
		}

		baseURL, err := url.Parse(config.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("invalid configured NetBox URL: %w", err)
		}

		// Never send the API token to a different host.
		if nextURL.Host != "" && nextURL.Host != baseURL.Host {
			return nil, fmt.Errorf("NetBox pagination URL changed host")
		}

		if nextURL.Host == "" {
			nextURL = baseURL.ResolveReference(nextURL)
		}

		endpoint = nextURL.String()
	}

	return devices, nil
}
