// slashMatches filters and ranks "/" autocomplete candidates for the Composer.
// Extracted so ranking (prefix before substring) can be unit-tested without
// mounting the React tree.
//
// Empty query keeps the input order (built-ins first, then skills, …). Non-empty
// queries put name-prefix hits ahead of substring hits so "/st" prefers
// "story-long-write" over "install-capability".

import type { CommandInfo } from "./types";

export function filterSlashMatches(
  commands: readonly CommandInfo[],
  query: string,
): CommandInfo[] {
  const q = query.toLowerCase();
  if (q === "") return [...commands];

  const prefix: CommandInfo[] = [];
  const substring: CommandInfo[] = [];
  for (const c of commands) {
    const name = c.name.toLowerCase();
    if (name.startsWith(q)) {
      prefix.push(c);
    } else if (name.includes(q)) {
      substring.push(c);
    }
  }
  const byName = (a: CommandInfo, b: CommandInfo) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
  prefix.sort(byName);
  substring.sort(byName);
  return [...prefix, ...substring];
}
