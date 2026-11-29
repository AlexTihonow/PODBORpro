// Черновая разметка вакансий движком правил (без модели).
//
//   node research/export-silver.ts [--exclude test.jsonl] ../web/data/vacancies.json > research/bert/silver.jsonl
//
// Читает тот же формат, что и eval-tags.ts: массив, либо { vacancies: [...] }, либо { items: [...] };
// навыки — строки или { name }. --exclude: файл(ы) с gold-вакансиями, которые нельзя брать в обучение.
// В выходе поле bucket: silver | review | non_it. Предки тегов тут не добавляются (их добавит train.py).

import { readFileSync } from "node:fs";
import { analyze, attributes, decide, dropAncestors, type Analysis } from "../src/ru/engine.ts";
import { childrenAt } from "../src/tags.ts";

interface Stored {
  id?: string | number;
  source?: string;
  external_id?: string;
  title: string;
  company?: string;
  skills_raw?: string[];
  skills?: (string | { name: string })[];
  description?: string;
}

type Walk = { tags: string[]; asks: string[]; nonIT: boolean };

function run(a: Analysis, path: string[] = []): Walk {
  if (path.length > 0 && !childrenAt(path)) return { tags: [path.join("/")], asks: [], nonIT: false };
  const d = decide(a, path);
  if (d.kind === "non_it") return { tags: [], asks: [], nonIT: true };
  if (d.kind === "stop") return { tags: path.length ? [path.join("/")] : [], asks: [], nonIT: false };
  if (d.kind === "ask") {
    return { tags: path.length ? [path.join("/")] : [], asks: [path.join("/") || "it"], nonIT: false };
  }
  const out: Walk = { tags: [], asks: [], nonIT: false };
  for (const pick of d.picks) {
    const sub = run(a, [...path, pick.key]);
    out.tags.push(...sub.tags);
    out.asks.push(...sub.asks);
  }
  return out;
}

const args = process.argv.slice(2);
const excludeFiles: string[] = [];
const files: string[] = [];
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--exclude") excludeFiles.push(args[++i]);
  else files.push(args[i]);
}

const readItems = (file: string): Stored[] => {
  const raw = JSON.parse(readFileSync(file, "utf8"));
  return Array.isArray(raw) ? raw : raw.vacancies ?? raw.items;
};

// id из gold, которые исключаем (бланк теста — jsonl с полем id)
const excluded = new Set<string>();
for (const f of excludeFiles) {
  for (const line of readFileSync(f, "utf8").split("\n")) {
    if (line.trim()) excluded.add(String(JSON.parse(line).id));
  }
}

const seen = new Set<string>();
for (const file of files) {
  for (const v of readItems(file)) {
    const id = v.id !== undefined ? String(v.id) : `${v.source}:${v.external_id}`;
    if (excluded.has(id)) continue;
    const skills = (v.skills_raw ?? v.skills ?? []).map((s) => (typeof s === "string" ? s : s.name));
    const text = (v.description ?? "").slice(0, 2400);

    // дубль: нормализованные title + company + первые 300 символов описания (2.2)
    const key = `${v.title}|${v.company ?? ""}|${text.slice(0, 300)}`.toLowerCase().replace(/\s+/g, " ");
    if (seen.has(key)) continue;
    seen.add(key);

    const a = analyze({ title: v.title, skills, text });
    const w = run(a);
    const tags = w.nonIT ? [] : dropAncestors([...w.tags, ...attributes(a).map((p) => p.join("/"))]);
    const bucket = w.nonIT ? "non_it" : w.asks.length > 0 || tags.length === 0 ? "review" : "silver";
    console.log(JSON.stringify({ id, title: v.title, company: v.company ?? "", skills, text, tags, bucket, asks: w.asks }));
  }
}
