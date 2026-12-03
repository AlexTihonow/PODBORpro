// Подготовка проверочной выборки к оценке RuBERT + Rules (без Laya).
//
//   node research/rubert-eval-prep.ts --gold gold.jsonl --train research/bert/labeled.jsonl \
//        --routing release/routing.json --out out/
//
// Пишет в --out:
//   inputs.jsonl          {id, text}: вход RuBERT "title [SEP] skills [SEP] description" (как в export-gold.ts)
//   pred_rules_only.jsonl {id, tags}: все теги движка правил; там, где раньше спрашивали Laya, остаёмся на текущем уровне
//   pred_rules.jsonl      {id, tags}: только теги из routing.rules — их Rules добавляет к RuBERT в гибриде
//   leaks.jsonl           {id, by}: вакансии gold, найденные в обучающей выборке (по id или тексту описания)
//   gold_clean.jsonl      gold без утечек — на нём считать итоговые метрики
//
// --routing необязателен: без него pred_rules.jsonl не пишется.

import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { analyze, attributes, decide, dropAncestors, type Analysis } from "../src/ru/engine.ts";
import { splitSkills } from "../src/ru/normalize.ts";
import { childrenAt } from "../src/tags.ts";
import { clean } from "./clean.ts";

interface GoldRow {
  id: string | number;
  title: string;
  skills?: string[];
  text?: string;
  description?: string;
  tags?: string[];
}

function arg(name: string): string | undefined {
  const i = process.argv.indexOf(`--${name}`);
  return i >= 0 ? process.argv[i + 1] : undefined;
}

function readJsonl<T>(path: string): T[] {
  return readFileSync(path, "utf8")
    .split("\n")
    .filter((l) => l.trim())
    .map((l) => JSON.parse(l) as T);
}

const goldPath = arg("gold");
const out = arg("out");
if (!goldPath || !out) {
  console.error("использование: node research/rubert-eval-prep.ts --gold gold.jsonl --out dir [--train labeled.jsonl] [--routing routing.json]");
  process.exit(2);
}
mkdirSync(out, { recursive: true });
const gold = readJsonl<GoldRow>(goldPath);
const jsonl = (rows: unknown[]) => rows.map((r) => JSON.stringify(r)).join("\n") + "\n";

// ——— Вход модели ———
// В gold поле text — описание вакансии, заголовок и навыки лежат отдельно.
const inputs = gold.map((g) => {
  const title = clean(g.title);
  const skills = splitSkills(g.skills ?? []).map(clean);
  const description = clean(g.description ?? g.text ?? "");
  return { id: g.id, text: `${title} [SEP] ${skills.join(", ")} [SEP] ${description}` };
});
writeFileSync(join(out, "inputs.jsonl"), jsonl(inputs));

// ——— Rules без Laya ———
function walk(a: Analysis, path: string[]): string[] {
  if (path.length > 0 && !childrenAt(path)) return [path.join("/")];
  const d = decide(a, path);
  switch (d.kind) {
    case "non_it":
      return [];
    case "pick":
      return d.picks.flatMap((p) => walk(a, [...path, p.key]));
    case "stop":
    case "ask": // раньше здесь отвечала Laya; теперь — без уточнения
      return path.length > 0 ? [path.join("/")] : [];
  }
}

function rulesTags(g: GoldRow): string[] {
  const a = analyze({ title: g.title, skills: g.skills ?? [], text: g.description ?? g.text ?? "" });
  const main = walk(a, []);
  const extra = decide(a, []).kind === "non_it" ? [] : attributes(a).map((p) => p.join("/"));
  return dropAncestors([...main, ...extra]).sort();
}

const rules = gold.map((g) => ({ id: g.id, tags: rulesTags(g) }));
writeFileSync(join(out, "pred_rules_only.jsonl"), jsonl(rules));

const routingPath = arg("routing");
if (routingPath) {
  const routing = JSON.parse(readFileSync(routingPath, "utf8")) as { rules: string[] };
  const ruleSet = new Set(routing.rules);
  // Тег правила ruleSet засчитывается вместе с предками (backend/node → backend), это делает оценщик.
  const onlyRules = rules.map((r) => ({ id: r.id, tags: r.tags.filter((t) => ruleSet.has(t)) }));
  writeFileSync(join(out, "pred_rules.jsonl"), jsonl(onlyRules));
}

// ——— Утечки в обучение ———
// Ноутбук исключал тест по r['id'], но в gold id — число (139210390), а в обучении строка
// ("headhunter:139210390"), поэтому исключение не срабатывало. Проверяем и по id, и по тексту.
const trainPath = arg("train");
if (trainPath) {
  const norm = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, "").slice(0, 300);
  const train = readJsonl<{ id: string; text: string }>(trainPath);
  const trainIds = new Set(train.map((t) => String(t.id).split(":").pop()));
  const trainTexts = new Set(train.map((t) => norm(clean(t.text.split("[SEP]").pop() ?? ""))));
  const leaks: { id: string | number; by: string[] }[] = [];
  for (const g of gold) {
    const by: string[] = [];
    if (trainIds.has(String(g.id).split(":").pop())) by.push("id");
    if (trainTexts.has(norm(clean(g.description ?? g.text ?? "")))) by.push("text");
    if (by.length) leaks.push({ id: g.id, by });
  }
  writeFileSync(join(out, "leaks.jsonl"), leaks.length ? jsonl(leaks) : "");
  const leaked = new Set(leaks.map((l) => String(l.id)));
  writeFileSync(join(out, "gold_clean.jsonl"), jsonl(gold.filter((g) => !leaked.has(String(g.id)))));
  console.error(`утечек в обучение: ${leaks.length} из ${gold.length}; gold_clean: ${gold.length - leaks.length}`);
}

const empty = rules.filter((r) => r.tags.length === 0).length;
console.error(`входов RuBERT: ${inputs.length}; Rules без тегов: ${empty}`);
