// Run: tsx src/__tests__/slash-matches.test.ts

import { filterSlashMatches } from "../lib/slashMatches";
import type { CommandInfo } from "../lib/types";

let passed = 0;
let failed = 0;

function eq(a: unknown, b: unknown, label: string) {
  if (JSON.stringify(a) === JSON.stringify(b)) {
    process.stdout.write(`  PASS  ${label}\n`);
    passed += 1;
  } else {
    process.stdout.write(`  FAIL  ${label}: expected ${JSON.stringify(b)}, got ${JSON.stringify(a)}\n`);
    failed += 1;
  }
}

function ok(cond: boolean, label: string) {
  if (cond) {
    process.stdout.write(`  PASS  ${label}\n`);
    passed += 1;
  } else {
    process.stdout.write(`  FAIL  ${label}\n`);
    failed += 1;
  }
}

function cmd(name: string, kind: CommandInfo["kind"] = "skill"): CommandInfo {
  return { name, description: name, kind };
}

console.log("\nslash matches");

const pool = [
  cmd("install-capability", "builtin"),
  cmd("skill", "builtin"),
  cmd("story-import"),
  cmd("story-long-write"),
  cmd("test", "builtin"),
];

const st = filterSlashMatches(pool, "st").map((c) => c.name);
eq(st.slice(0, 2), ["story-import", "story-long-write"], "prefix hits rank first for /st");
ok(st.indexOf("story-long-write") < st.indexOf("install-capability"), "story-* before install-capability");
ok(st.indexOf("story-long-write") < st.indexOf("test"), "story-* before test");
eq(
  filterSlashMatches(pool, "story-long-write").map((c) => c.name),
  ["story-long-write"],
  "full skill name matches exactly",
);
eq(
  filterSlashMatches(pool, "").map((c) => c.name),
  pool.map((c) => c.name),
  "empty query keeps input order",
);

console.log(`\n${passed} passed, ${failed} failed, ${passed + failed} total`);
if (failed > 0) process.exit(1);
