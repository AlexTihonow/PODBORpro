// Ручная разметка из vacancies.json в JSONL для обучения ruBERT.
//
//   node research/export-gold.ts ../scraper/data/vacancies.json > research/bert/labeled.jsonl
//   node research/export-gold.ts --all ../scraper/data/vacancies.json     # и разметку правил/Laya тоже
//
// По умолчанию берёт только вакансии с tagged_with = "manual/claude" (ручная разметка).
// Одна строка — одна вакансия:
//   {"id","source","company","title","text","tags","grade","work_format"}
// text = "{title} [SEP] {навыки через ", "} [SEP] {описание}", регистр сохраняется.
// tags — самые глубокие узлы без префикса it/, предков добавляет train.py;
// пустой список — вакансия не из IT. Сводка печатается в stderr.

import { readFileSync } from "node:fs";
import { dropAncestors } from "../src/ru/engine.ts";
import { splitSkills } from "../src/ru/normalize.ts";
import { clean } from "./clean.ts";

interface Tag {
  path: string;
}
interface Stored {
  source: string;
  external_id: string;
  title: string;
  company?: string;
  skills_raw?: string[] | null;
  description?: string | null;
  content_hash?: string;
  tags?: Tag[] | null;
  labels?: { grade?: { value: string | null } | null; work_format?: { value: string | null } | null } | null;
  tagged_with?: string | null;
}

const LABELS = new Set<string>(JSON.parse(readFileSync(new URL("bert/labels.json", import.meta.url), "utf8")));

// Пути из старых версий дерева тегов.
const LEGACY: Record<string, string> = {
  "analytics/system": "analytics",
  "analytics/business": "analytics",
  "data/science": "ai/ml",
  "data/engineering": "data",
};

const args = process.argv.slice(2);
const all = args.includes("--all");
const files = args.filter((a) => a !== "--all");
if (files.length === 0) {
  console.error("использование: node research/export-gold.ts [--all] vacancies.json...");
  process.exit(2);
}

const seen = new Set<string>();
const stats = { written: 0, nonIT: 0, skippedUnlabeled: 0, duplicates: 0 };
const unknown = new Map<string, number>();
const perTag = new Map<string, number>();

for (const file of files) {
  const raw = JSON.parse(readFileSync(file, "utf8"));
  const items: Stored[] = Array.isArray(raw) ? raw : raw.vacancies;
  for (const v of items) {
    const manual = v.tagged_with === "manual/claude";
    if (!manual && !(all && v.tags)) {
      stats.skippedUnlabeled++;
      continue;
    }
    const title = clean(v.title);
    const description = clean(v.description ?? "");
    const dupKey = v.content_hash || `${title}|${v.company ?? ""}|${description.slice(0, 300)}`.toLowerCase();
    if (seen.has(dupKey)) {
      stats.duplicates++;
      continue;
    }
    seen.add(dupKey);

    const paths: string[] = [];
    for (const t of v.tags ?? []) {
      let p = t.path.replace(/^it\//, "");
      p = LEGACY[p] ?? p;
      if (LABELS.has(p)) paths.push(p);
      else unknown.set(p, (unknown.get(p) ?? 0) + 1);
    }
    const tags = dropAncestors([...new Set(paths)]).sort();
    if (tags.length === 0) stats.nonIT++;
    for (const t of tags) perTag.set(t, (perTag.get(t) ?? 0) + 1);

    const skills = splitSkills(v.skills_raw ?? []).map(clean);
    console.log(
      JSON.stringify({
        id: `${v.source}:${v.external_id}`,
        source: v.source,
        company: v.company ?? "",
        title,
        text: `${title} [SEP] ${skills.join(", ")} [SEP] ${description}`,
        tags,
        grade: v.labels?.grade?.value ?? null,
        work_format: v.labels?.work_format?.value ?? null,
        label_source: manual ? "manual" : "auto",
      }),
    );
    stats.written++;
  }
}

console.error(
  `записано ${stats.written} (не IT ${stats.nonIT}), без разметки пропущено ${stats.skippedUnlabeled}, дублей ${stats.duplicates}`,
);
if (unknown.size > 0) console.error("неизвестные теги (отброшены):", Object.fromEntries(unknown));
console.error(
  "примеров на тег:",
  [...perTag].sort((a, b) => b[1] - a[1]).map(([t, n]) => `${t} ${n}`).join(", "),
);
