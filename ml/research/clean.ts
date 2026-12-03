// Очистка текста вакансии — та же, что при выгрузке обучающей выборки для ruBERT.
// Используется и для обучения (export-gold.ts), и для оценки (rubert-eval-prep.ts).

import { fixHomoglyphs } from "../src/ru/normalize.ts";

const INVISIBLE = /[­​-‏‪-‮⁠-⁤﻿]/g;
const DASHES = /[‐-―−]/g;
// Кнопки и подвалы страниц hh.ru, которые иногда попадают в описание.
const JUNK = /^(откликнуться|показать контакты|похожие вакансии|вакансия опубликована.*|адрес|задайте вопрос работодателю.*)$/i;

export function clean(text: string): string {
  return fixHomoglyphs(text.normalize("NFKC").replace(INVISIBLE, ""))
    .replace(DASHES, "-")
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line && !JUNK.test(line))
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();
}
