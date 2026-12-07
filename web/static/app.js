
const table = document.getElementById("pdu-table");
const metricGrid = document.getElementById("metric-grid");
let selectedRow = null;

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

    for (const [name, reading] of Object.entries(metrics)) {
        const card = document.createElement("article");
        card.className = "metric-card";

        const title = document.createElement("p");
        title.textContent = name.replaceAll("_", " ");

        const value = document.createElement("h3");

        value.textContent = reading.value == null
            ? "Unavailable"
            : `${reading.value} ${reading.unit}`;

        const status = document.createElement("span");
        status.className = "metric-status";
        status.textContent = reading.status.replaceAll("_", " ");

        card.append(title, value, status);
        metricGrid.appendChild(card);
    }

    document.getElementById("pdu-details").scrollIntoView({
        behavior: "smooth",
        block: "start"
    });
}

document.getElementById("refresh-button").addEventListener("click", loadPDUs);

loadPDUs();
