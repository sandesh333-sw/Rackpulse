const table = document.getElementById("pdu-table");
const metricGrid = document.getElementById("metric-grid");
let selectedRow = null;

function filterInventory() {
    const searchInput = document.getElementById("pdu-search");
    const emptyMessage = document.getElementById("search-empty");

    if (!searchInput || !emptyMessage) {
        return;
    }

    const query = searchInput.value.trim().toLowerCase();
    const rows = table.querySelectorAll("tr");

    let visibleRows = 0;

    for (const row of rows) {
        const matches = row.textContent.toLowerCase().includes(query);

        row.hidden = !matches;

        if (matches) {
            visibleRows++;
        }
    }

    emptyMessage.hidden = visibleRows > 0;
}

async function loadPDUs() {
    const refreshButton = document.getElementById("refresh-button");

    refreshButton.disabled = true;
    table.replaceChildren();

    try {
        const response = await fetch("/api/v1/pdus");

        if (!response.ok) {
            throw new Error(`API returned HTTP ${response.status}`);
        }

        const pdus = await response.json();

        let totalMetrics = 0;
        let devicesWithReadings = 0;

        for (const pdu of pdus) {
            const metrics = Object.keys(pdu.readings?.metrics || {}).length;

            totalMetrics += metrics;

            if (metrics > 0) {
                devicesWithReadings++;
            }

            const row = document.createElement("tr");
            row.style.cursor = "pointer";

            const values = [
                pdu.name,
                pdu.manufacturer,
                pdu.model,
                pdu.ip_address,
                pdu.rack_number,
                metrics
            ];

            for (const value of values) {
                const cell = document.createElement("td");
                cell.textContent = value ?? "--";
                row.appendChild(cell);
            }

            row.addEventListener("click", () => {
                if (selectedRow) {
                    selectedRow.classList.remove("selected");
                }

                row.classList.add("selected");
                selectedRow = row;

                showPDUDetails(pdu);
            });

            table.appendChild(row);
        }

        document.getElementById("total-pdus").textContent = pdus.length;
        document.getElementById("total-metrics").textContent = totalMetrics;
        document.getElementById("devices-with-readings").textContent =
            devicesWithReadings;

        document.getElementById("last-updated").textContent =
            `Last updated: ${new Date().toLocaleTimeString()}`;

        filterInventory();

    } catch (error) {
        table.replaceChildren();

        const row = document.createElement("tr");
        const cell = document.createElement("td");

        cell.colSpan = 6;
        cell.textContent = `Failed to load inventory: ${error.message}`;

        row.appendChild(cell);
        table.appendChild(row);

    } finally {
        refreshButton.disabled = false;
    }
}

function showPDUDetails(pdu) {
    const placeholder = document.getElementById("details-placeholder");
    const metrics = pdu.readings?.metrics || {};

    placeholder.textContent =
        `${pdu.name} | ${pdu.manufacturer} ${pdu.model} | ` +
        `Rack ${pdu.rack_number} | ${pdu.ip_address}`;

    metricGrid.replaceChildren();

    const labels = {
        input_voltage: "Input voltage",
        phase_1: "Phase 1 current",
        bank_1: "Bank 1 current",
        bank_2: "Bank 2 current",
        total_power: "Total power",
        phase_1_warning: "Phase 1 warning threshold",
        bank_1_warning: "Bank 1 warning threshold",
        bank_2_warning: "Bank 2 warning threshold"
    };

    const entries = Object.entries(metrics);

    const measurements = entries.filter(
        ([name]) => !name.endsWith("_warning")
    );

    const thresholds = entries.filter(
        ([name]) => name.endsWith("_warning")
    );

    function addGroup(title, groupEntries) {
        if (groupEntries.length === 0) {
            return;
        }

        const heading = document.createElement("h3");
        heading.className = "metric-group-title";
        heading.textContent = title;
        metricGrid.appendChild(heading);

        for (const [name, reading] of groupEntries) {
            const card = document.createElement("article");
            card.className = "metric-card";

            const label = document.createElement("p");
            label.textContent = labels[name] ||
                name.replaceAll("_", " ");

            const value = document.createElement("h3");

            if (reading.value == null) {
                value.textContent = "Unavailable";
            } else {
                const formattedValue = Number(reading.value)
                    .toFixed(2)
                    .replace(/\.?0+$/, "");

                value.textContent =
                    `${formattedValue} ${reading.unit || ""}`.trim();
            }

            const status = document.createElement("span");
            const readingStatus = reading.status || "unavailable";

            status.className =
                `metric-status status-${readingStatus.replaceAll("_", "-")}`;

            status.textContent = readingStatus.replaceAll("_", " ");

            card.append(label, value, status);
            metricGrid.appendChild(card);
        }
    }

    addGroup("Measurements", measurements);
    addGroup("Warning thresholds", thresholds);

    document.getElementById("pdu-details").scrollIntoView({
        behavior: "smooth",
        block: "start"
    });
}

document.getElementById("pdu-search").addEventListener(
    "input",
    filterInventory
);

document.getElementById("refresh-button").addEventListener(
    "click",
    loadPDUs
);

loadPDUs();