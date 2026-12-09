const table = document.getElementById("pdu-table");
const metricGrid = document.getElementById("metric-grid");
let selectedRow = null;
let selectedPDUName = null;
let detailsRequestID = 0;
let detailsAbortController = null;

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

function cancelDetailRequest() {
    if (detailsAbortController) {
        detailsAbortController.abort();
        detailsAbortController = null;
    }
}

function supportedMetricCount(pdu) {
    const metrics = Object.values(pdu.readings?.metrics || {});

    return metrics.filter(
        (reading) => reading.status !== "not_applicable"
    ).length;
}

async function loadPDUs() {
    const refreshButton = document.getElementById("refresh-button");
    const previouslySelectedName = selectedPDUName;

    cancelDetailRequest();

    // Ignore any detail response that belongs to the inventory being replaced.
    detailsRequestID++;

    refreshButton.disabled = true;
    table.replaceChildren();

    try {
        const response = await fetch("/api/v1/pdus");

        if (!response.ok) {
            throw new Error("API returned HTTP " + response.status);
        }

        const pdus = await response.json();

        let totalMetrics = 0;
        let devicesWithMetrics = 0;

        for (const pdu of pdus) {
            const metrics = supportedMetricCount(pdu);

            totalMetrics += metrics;

            if (metrics > 0) {
                devicesWithMetrics++;
            }

            const row = document.createElement("tr");
            row.dataset.pduName = pdu.name ?? "";
            row.style.cursor = "pointer";

            const values = [
                pdu.name,
                pdu.manufacturer,
                pdu.model,
                pdu.ip_address || "Unassigned",
                pdu.rack_number,
                metrics
            ];

            for (const value of values) {
                const cell = document.createElement("td");
                cell.textContent = value ?? "--";
                row.appendChild(cell);
            }

            row.addEventListener("click", () => {
                selectPDU(pdu, row);
            });

            table.appendChild(row);
        }

        document.getElementById("total-pdus").textContent = pdus.length;
        document.getElementById("total-metrics").textContent = totalMetrics;
        const devicesWithMetricsElement = document.getElementById("devices-with-metrics");
        if (devicesWithMetricsElement) {
            devicesWithMetricsElement.textContent =
            devicesWithMetrics;
        }

        document.getElementById("last-updated").textContent =
            "Inventory refreshed: " + new Date().toLocaleTimeString();

        filterInventory();

        if (previouslySelectedName) {
            const selectedPDU = pdus.find(
                (pdu) => pdu.name === previouslySelectedName
            );

            if (selectedPDU) {
                const selectedDeviceRow = Array.from(
                    table.querySelectorAll("tr")
                ).find((row) => row.dataset.pduName === selectedPDU.name);

                if (selectedDeviceRow) {
                    selectPDU(selectedPDU, selectedDeviceRow, false);
                }
            } else {
                selectedPDUName = null;
                selectedRow = null;
                document.getElementById("details-placeholder").textContent =
                    "Select a PDU from the inventory to view its readings.";
                metricGrid.replaceChildren();
            }
        }

    } catch (error) {
        table.replaceChildren();

        const row = document.createElement("tr");
        const cell = document.createElement("td");

        cell.colSpan = 6;
        cell.textContent = "Failed to load inventory: " + error.message;

        row.appendChild(cell);
        table.appendChild(row);

    } finally {
        refreshButton.disabled = false;
    }
}

function selectPDU(pdu, row, scroll = true) {
    cancelDetailRequest();

    if (selectedRow) {
        selectedRow.classList.remove("selected");
    }

    row.classList.add("selected");
    selectedRow = row;
    selectedPDUName = pdu.name;

    const requestID = ++detailsRequestID;

    // Show inventory and the current unavailable placeholders immediately.
    showPDUDetails(pdu, scroll);
    if (!pdu.ip_address) {
        return;
    }
    const placeholder = document.getElementById("details-placeholder");
    if (supportedMetricCount(pdu) === 0) {
        placeholder.textContent += " | No supported readings for this model.";
        return;
    }
    placeholder.textContent += " | Loading readings...";
    loadPDUReadings(pdu, requestID);
}

async function loadPDUReadings(pdu, requestID) {
    const controller = new AbortController();
    detailsAbortController = controller;

    try {
        const response = await fetch(
            "/api/v1/pdus/" + encodeURIComponent(pdu.name),
            { signal: controller.signal }
        );

        if (!response.ok) {
            const errorBody = (await response.text()).trim();
            const statusMessage = "API returned HTTP " + response.status;
            throw new Error(
                errorBody ? statusMessage + ": " + errorBody : statusMessage
            );
        }

        const detailedPDU = await response.json();

        if (
            requestID !== detailsRequestID ||
            selectedPDUName !== pdu.name
        ) {
            return;
        }

        showPDUDetails(detailedPDU, false);
    } catch (error) {
        if (
            error.name === "AbortError" ||
            requestID !== detailsRequestID ||
            selectedPDUName !== pdu.name
        ) {
            return;
        }

        const placeholder = document.getElementById("details-placeholder");
        placeholder.textContent =
            pduSummary(pdu) + " | Readings unavailable: " + error.message;
    } finally {
        if (detailsAbortController === controller) {
            detailsAbortController = null;
        }
    }
}

function pduSummary(pdu) {
    const address = pdu.ip_address || "not assigned in NetBox";

    return pdu.name + " | " + pdu.manufacturer + " " + pdu.model +
        " | Rack " + pdu.rack_number + " | IP " + address;
}

function showPDUDetails(pdu, scroll = true) {
    const placeholder = document.getElementById("details-placeholder");
    const metrics = pdu.readings?.metrics || {};

    placeholder.textContent = pduSummary(pdu);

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

    if (scroll) {
        document.getElementById("pdu-details").scrollIntoView({
            behavior: "smooth",
            block: "start"
        });
    }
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