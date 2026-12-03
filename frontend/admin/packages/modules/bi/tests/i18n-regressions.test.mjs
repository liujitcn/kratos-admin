import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { getChartTypes } from "../src/engine/chart-types.ts";
import { describeBiTimeRange } from "../src/query-summary.ts";

for (const locale of ["zh-CN", "zh-TW", "en-US", "ja-JP"]) {
  const messages = JSON.parse(readFileSync(new URL(`../src/locales/${locale}.json`, import.meta.url), "utf8"));
  test(`${locale} displays an exclusive timestamp and every built-in chart type`, () => {
    const start = "2026-12-01T12:00:00Z";
    const end = "2026-12-02T12:00:00Z";
    const description = describeBiTimeRange({ start, end, end_exclusive: true }, (key, params) => {
      assert.ok(messages[key], `missing ${key}`);
      return messages[key].replace(/\{(\w+)\}/g, (_, name) => params[name]);
    });
    assert.ok(description.includes(start));
    assert.ok(description.includes(end));
    for (const type of [...getChartTypes(), "metric", "metric_grid", "pivot", "graph"]) {
      assert.ok(messages[`bi.card.chart.${type}`], `missing chart type ${type}`);
    }
  });
}
