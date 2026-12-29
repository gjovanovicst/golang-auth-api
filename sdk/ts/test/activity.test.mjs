import { strict as assert } from "node:assert";
import test from "node:test";

import { AuthClient } from "../dist/esm/index.js";

const APP_ID = "00000000-0000-0000-0000-000000000001";

function authenticatedClient(fetchImpl) {
	const client = new AuthClient({ baseUrl: "http://auth.test", appId: APP_ID, fetch: fetchImpl });
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });
	return client;
}

function jsonResponse(body, headers = {}) {
	return new Response(JSON.stringify(body), {
		headers: { "content-type": "application/json", ...headers },
	});
}

test("activityLogs sends filters and returns pagination", async () => {
	let seen;
	const client = authenticatedClient(async (url, init) => {
		seen = { url: url.toString(), method: init.method };
		return jsonResponse({
			data: [{ id: "log-1", event_type: "LOGIN", timestamp: "2026-01-02T00:00:00Z" }],
			pagination: { page: 2, limit: 10, total_records: 11 },
		});
	});

	const page = await client.activityLogs({
		page: 2,
		limit: 10,
		eventType: "LOGIN",
		startDate: "2026-01-01",
		endDate: "2026-01-31",
	});
	const url = new URL(seen.url);
	assert.equal(url.pathname, "/activity-logs");
	assert.equal(url.searchParams.get("page"), "2");
	assert.equal(url.searchParams.get("limit"), "10");
	assert.equal(url.searchParams.get("event_type"), "LOGIN");
	assert.equal(url.searchParams.get("start_date"), "2026-01-01");
	assert.equal(url.searchParams.get("end_date"), "2026-01-31");
	assert.equal(page.data[0].id, "log-1");
	assert.equal(page.pagination.total_records, 11);
});

test("activityLog and event types", async () => {
	const client = authenticatedClient(async (url) => {
		if (url.toString().endsWith("/event-types")) {
			return jsonResponse({ event_types: ["LOGIN", "LOGOUT"] });
		}
		return jsonResponse({ id: "log-1", event_type: "LOGIN", details: { method: "password" } });
	});

	const log = await client.activityLog("log-1");
	assert.equal(log.event_type, "LOGIN");
	assert.deepEqual(log.details, { method: "password" });
	await assert.rejects(() => client.activityLog(""), /activity-log ID/);
	assert.deepEqual(await client.activityLogEventTypes(), ["LOGIN", "LOGOUT"]);
});

test("JSON export parses the payload and truncation header", async () => {
	const client = authenticatedClient(async (url) => {
		assert.equal(new URL(url).searchParams.get("format"), "json");
		return jsonResponse(
			{ data: [{ id: "log-1" }], count: 1, truncated: false, exported_at: "2026-01-02T00:00:00Z" },
			{ "x-export-truncated": "true" },
		);
	});

	const result = await client.exportActivityLogs({ eventType: "LOGIN" });
	assert.equal(result.format, "json");
	assert.equal(result.truncated, true);
	assert.equal(result.json.count, 1);
});

test("CSV export returns raw text and rejects unknown formats", async () => {
	const client = authenticatedClient(async (url) => {
		assert.equal(new URL(url).searchParams.get("format"), "csv");
		return new Response("\uFEFFid,event_type\nlog-1,LOGIN\n", {
			headers: { "content-type": "text/csv; charset=utf-8", "x-export-truncated": "true" },
		});
	});

	const result = await client.exportActivityLogs({ format: "csv" });
	assert.equal(result.format, "csv");
	assert.equal(result.truncated, true);
	assert.ok(result.csv.startsWith("id,event_type"));
	await assert.rejects(() => client.exportActivityLogs({ format: "xlsx" }), /json or csv/);
});
