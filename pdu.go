package main

type PDU struct {
	Name         string  `json:"name"`
	IPAddress    string  `json:"ip_address"`
	RackNumber   string  `json:"rack_number"`
	Location     string  `json:"location"`
	Role         string  `json:"role"`
	Tenant       string  `json:"tenant"`
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	Readings     Reading `json:"readings"`
}

func samplePDUs() []PDU {
	pdu1 := NewPDU("pdu389")
	pdu1.IPAddress = "192.0.2.10"
	pdu1.RackNumber = "160"
	pdu1.Location = "Row 7"
	pdu1.Role = "Compute"
	pdu1.Tenant = "Tier1"
	pdu1.Manufacturer = "APC"
	pdu1.Model = "AP8953"
	addDemoReadings(&pdu1, 230.4, 8.2, 4.1, 3.8, 1.85, 16, 12, 12)

	pdu2 := NewPDU("pdu390")
	pdu2.IPAddress = "192.0.2.11"
	pdu2.RackNumber = "160"
	pdu2.Location = "Row 7"
	pdu2.Role = "Compute"
	pdu2.Tenant = "Tier1"
	pdu2.Manufacturer = "APC"
	pdu2.Model = "AP9953"
	addDemoReadings(&pdu2, 229.8, 9.1, 4.5, 4.2, 2.05, 16, 12, 12)

	pdu3 := NewPDU("pdu522")
	pdu3.IPAddress = "192.0.2.12"
	pdu3.RackNumber = "150"
	pdu3.Location = "Row 3"
	pdu3.Role = "Mixed"
	pdu3.Tenant = "Tier1"
	pdu3.Manufacturer = "Eaton"
	pdu3.Model = "Eaton-24-Port"
	addDemoReadings(&pdu3, 231.1, 7.6, 3.9, 3.5, 1.72, 16, 12, 12)

	return []PDU{pdu1, pdu2, pdu3}
}

func addDemoReadings(
	pdu *PDU,
	voltage, phase1, bank1, bank2, power float64,
	phaseWarning, bank1Warning, bank2Warning float64,
) {
	pdu.Readings.Metrics = map[string]MetricReading{
		"input_voltage":   demoMetric(voltage, "V"),
		"phase_1":         demoMetric(phase1, "A"),
		"bank_1":          demoMetric(bank1, "A"),
		"bank_2":          demoMetric(bank2, "A"),
		"total_power":     demoMetric(power, "kW"),
		"phase_1_warning": demoMetric(phaseWarning, "A"),
		"bank_1_warning":  demoMetric(bank1Warning, "A"),
		"bank_2_warning":  demoMetric(bank2Warning, "A"),
	}
}

func demoMetric(value float64, unit string) MetricReading {
	return MetricReading{
		Value:  &value,
		Unit:   unit,
		Status: MetricStatusOk,
	}
}

func NewPDU(name string) PDU {
	return PDU{
		Name: name,
		Readings: Reading{
			Metrics: make(map[string]MetricReading),
		},
	}
}
