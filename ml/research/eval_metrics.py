#!/usr/bin/env python3
"""Оценка иерархической многометочной классификации тегов (раздел 9 rubert-training.md).

Зависимость только numpy.

Формат данных (jsonl, одна вакансия на строку):
  gold:  {"id": "...", "tags": ["backend/go", "ai/assisted"]}     # самые глубокие узлы, без префикса it/
  pred:  {"id": "...", "tags": [...], "needs_review": false}      # то же + опционально needs_review
Предков добавляем сами (as in train.py: with_ancestors).

Примеры:
  # сравнение систем из 9.2 (правила / правила+Laya / ruBERT / правила+ruBERT)
  python eval_metrics.py eval --labels labels.json --gold test.jsonl \
      --pred rules=pred_rules.jsonl --pred rules_laya=pred_laya.jsonl \
      --pred rules_rubert=pred_rubert.jsonl \
      --baseline rules_laya --candidate rules_rubert --out report.json --md report.md

  # ruBERT напрямую из логитов (порядок строк = порядок в gold) + пороги из thresholds.py
  python eval_metrics.py eval --labels labels.json --gold test.jsonl \
      --logits rubert=bert/out/test_logits.npy --thresholds bert/out/thresholds.json

  # согласие двух разметчиков (3.5), порог >= 0.85
  python eval_metrics.py agreement --labels labels.json --a ann1.jsonl --b ann2.jsonl
"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

import numpy as np

N_BOOT = 1000
SEED = 42


# ---------- разметка и матрицы ----------

def with_ancestors(tags):
    out = set()
    for t in tags:
        parts = t.split("/")
        for k in range(1, len(parts) + 1):
            out.add("/".join(parts[:k]))
    return out


def read_jsonl(path):
    with open(path, encoding="utf8") as f:
        return [json.loads(line) for line in f if line.strip()]


def to_matrix(tag_lists, l2i):
    m = np.zeros((len(tag_lists), len(l2i)), dtype=bool)
    for r, tags in enumerate(tag_lists):
        for t in with_ancestors(tags):
            if t not in l2i:
                raise KeyError(f"тег '{t}' отсутствует в labels.json (устаревший тег из 1.3?)")
            m[r, l2i[t]] = True
    return m


def label_groups(labels):
    top = np.array([("/" not in l) for l in labels])
    leaf = np.array([not any(o.startswith(l + "/") for o in labels) for l in labels])
    return top, leaf


# ---------- декодирование вероятностей (9.3) ----------

def decode(probs, labels, thresholds, review_low=0.3):
    """Пороги по классам → согласование с деревом → needs_review. Возвращает (bool-матрица, needs_review)."""
    l2i = {l: i for i, l in enumerate(labels)}
    thr = np.array([thresholds.get(l, 0.5) for l in labels])
    b = probs >= thr
    raw = b.copy()
    # правила 1-2: если лист прошёл порог, родители включаются
    for i, l in enumerate(labels):
        if "/" in l:
            parts = l.split("/")
            for k in range(1, len(parts)):
                b[:, l2i["/".join(parts[:k])]] |= raw[:, i]
    # правило 4: тегов нет, но максимум в зоне [review_low, порог)
    empty = ~b.any(1)
    in_zone = (probs.max(1) >= review_low) & empty
    return b, in_zone


def violations(raw_bool, labels):
    """Доля вакансий, где есть лист без родителя (до постобработки)."""
    l2i = {l: i for i, l in enumerate(labels)}
    bad = np.zeros(len(raw_bool), dtype=bool)
    for i, l in enumerate(labels):
        if "/" in l:
            parent = "/".join(l.split("/")[:-1])
            bad |= raw_bool[:, i] & ~raw_bool[:, l2i[parent]]
    return float(bad.mean())


# ---------- метрики ----------

def _f1(tp, fp, fn):
    d = 2 * tp + fp + fn
    return np.where(d > 0, 2 * tp / np.maximum(d, 1), 0.0)


def counts(Y, P):
    return (Y & P), (~Y & P), (Y & ~P)  # построчные tp, fp, fn


def scalar_metrics(Y, P, top, leaf, tp=None, fp=None, fn=None):
    if tp is None:
        tp, fp, fn = counts(Y, P)
    TP, FP, FN = tp.sum(0), fp.sum(0), fn.sum(0)
    support = Y.sum(0)
    f1 = _f1(TP, FP, FN)
    present = support > 0
    micro = float(_f1(TP.sum(), FP.sum(), FN.sum()))
    macro = float(f1[present].mean()) if present.any() else 0.0

    def micro_on(mask):
        return float(_f1(TP[mask].sum(), FP[mask].sum(), FN[mask].sum()))

    gold_it, pred_it = Y.any(1), P.any(1)
    return {
        "micro_f1": micro,
        "macro_f1": macro,  # по классам, у которых есть примеры в gold
        "micro_f1_top": micro_on(top),
        "micro_f1_leaf": micro_on(leaf),
        "exact_match": float((Y == P).all(1).mean()),
        "non_it_accuracy": float((gold_it == pred_it).mean()),
        "non_it_recall": float((~pred_it[~gold_it]).mean()) if (~gold_it).any() else float("nan"),
        "it_recall": float(pred_it[gold_it].mean()) if gold_it.any() else float("nan"),
    }


def per_class(Y, P, labels):
    tp, fp, fn = (c.sum(0) for c in counts(Y, P))
    f1 = _f1(tp, fp, fn)
    prec = np.where(tp + fp > 0, tp / np.maximum(tp + fp, 1), 0.0)
    rec = np.where(tp + fn > 0, tp / np.maximum(tp + fn, 1), 0.0)
    return [
        {"label": l, "support": int(Y[:, i].sum()),
         "tp": int(tp[i]), "fp": int(fp[i]), "fn": int(fn[i]),
         "precision": float(prec[i]),
         "recall": float(rec[i]), "f1": float(f1[i])}
        for i, l in enumerate(labels)
    ]


def bootstrap(Ys, Ps, top, leaf, keys=("micro_f1", "macro_f1", "non_it_accuracy"), n_boot=N_BOOT):
    """Бутстреп по вакансиям. Ps — dict имя→матрица. Один набор индексов для всех систем (парное сравнение)."""
    rng = np.random.default_rng(SEED)
    n = len(Ys)
    cache = {name: counts(Ys, P) for name, P in Ps.items()}
    samples = {name: {k: [] for k in keys} for name in Ps}
    for _ in range(n_boot):
        idx = rng.integers(0, n, n)
        for name, P in Ps.items():
            tp, fp, fn = cache[name]
            m = scalar_metrics(Ys[idx], P[idx], top, leaf, tp[idx], fp[idx], fn[idx])
            for k in keys:
                samples[name][k].append(m[k])
    return {name: {k: np.array(v) for k, v in d.items()} for name, d in samples.items()}


def ci(a):
    lo, hi = np.percentile(a, [2.5, 97.5])
    return float(lo), float(hi)


# ---------- команды ----------

def cmd_eval(args):
    labels = json.load(open(args.labels, encoding="utf8"))
    l2i = {l: i for i, l in enumerate(labels)}
    top, leaf = label_groups(labels)
    gold = read_jsonl(args.gold)
    ids = [g["id"] for g in gold]
    Y = to_matrix([g["tags"] for g in gold], l2i)

    systems, review = {}, {}
    for spec in args.pred or []:
        name, path = spec.split("=", 1)
        by_id = {p["id"]: p for p in read_jsonl(path)}
        missing = [i for i in ids if i not in by_id]
        if missing:
            sys.exit(f"{name}: нет предсказаний для {len(missing)} вакансий из gold (например {missing[0]})")
        systems[name] = to_matrix([by_id[i]["tags"] for i in ids], l2i)
        review[name] = np.array([bool(by_id[i].get("needs_review")) for i in ids])

    viol = {}
    thresholds = json.load(open(args.thresholds, encoding="utf8")) if args.thresholds else {}
    for spec in args.logits or []:
        name, path = spec.split("=", 1)
        logits = np.load(path)
        if logits.shape != Y.shape:
            sys.exit(f"{name}: форма логитов {logits.shape} != gold {Y.shape} (порядок/число строк, labels.json)")
        probs = 1 / (1 + np.exp(-logits))
        thr = np.array([thresholds.get(l, 0.5) for l in labels])
        viol[name] = violations(probs >= thr, labels)
        systems[name], review[name] = decode(probs, labels, thresholds)

    if not systems:
        sys.exit("нужен хотя бы один --pred или --logits")

    boots = bootstrap(Y, systems, top, leaf, n_boot=args.boot)
    report = {"n_test": int(len(Y)), "n_non_it": int((~Y.any(1)).sum()), "systems": {}}
    for name, P in systems.items():
        m = scalar_metrics(Y, P, top, leaf)
        m["needs_review_rate"] = float(review[name].mean())
        if name in viol:
            m["hierarchy_violations_before_fix"] = viol[name]
        m["ci95"] = {k: ci(boots[name][k]) for k in boots[name]}
        m["per_class"] = per_class(Y, P, labels)
        report["systems"][name] = m

    if args.baseline and args.candidate:
        b, c = args.baseline, args.candidate
        d_macro = boots[c]["macro_f1"] - boots[b]["macro_f1"]
        d_non = boots[c]["non_it_accuracy"] - boots[b]["non_it_accuracy"]
        lo_n, hi_n = ci(d_non)
        lo_m, hi_m = ci(d_macro)
        mm = report["systems"]
        better_macro = mm[c]["macro_f1"] > mm[b]["macro_f1"]
        not_worse_non = mm[c]["non_it_accuracy"] >= mm[b]["non_it_accuracy"]
        report["decision"] = {
            "candidate": c, "baseline": b,
            "delta_macro_f1": mm[c]["macro_f1"] - mm[b]["macro_f1"], "delta_macro_f1_ci95": [lo_m, hi_m],
            "delta_non_it_accuracy": mm[c]["non_it_accuracy"] - mm[b]["non_it_accuracy"],
            "delta_non_it_accuracy_ci95": [lo_n, hi_n],
            "rule_9_2_passed": bool(better_macro and not_worse_non),
            "macro_gain_significant": bool(lo_m > 0),
        }

    Path(args.out).write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf8")
    md = render_md(report)
    if args.md:
        Path(args.md).write_text(md, encoding="utf8")
    print(md)


def fmt(m, k, d=3):
    v = m[k]
    lo, hi = m["ci95"][k] if k in m["ci95"] else (None, None)
    s = f"{v:.{d}f}"
    return f"{s} [{lo:.{d}f}; {hi:.{d}f}]" if lo is not None else s


def render_md(report):
    s = report["systems"]
    out = [f"# Оценка на test (n={report['n_test']}, из них не-IT: {report['n_non_it']})", "",
           "В скобках — 95% доверительный интервал (бутстреп по вакансиям).", "",
           "| Система | micro-F1 | macro-F1 | точность «не IT» | F1 верх. уровня | F1 листьев | exact | needs_review |",
           "|---|---|---|---|---|---|---|---|"]
    for name, m in s.items():
        out.append(f"| {name} | {fmt(m, 'micro_f1')} | {fmt(m, 'macro_f1')} | {fmt(m, 'non_it_accuracy')} | "
                   f"{m['micro_f1_top']:.3f} | {m['micro_f1_leaf']:.3f} | {m['exact_match']:.3f} | "
                   f"{m['needs_review_rate']:.1%} |")
    d = report.get("decision")
    if d:
        out += ["", f"## Решение (9.2): {d['candidate']} vs {d['baseline']}", "",
                f"- Δ macro-F1 = {d['delta_macro_f1']:+.3f}, 95% ДИ [{d['delta_macro_f1_ci95'][0]:+.3f}; {d['delta_macro_f1_ci95'][1]:+.3f}]"
                f" — {'значимо' if d['macro_gain_significant'] else 'не значимо (ДИ включает 0)'}",
                f"- Δ точность «не IT» = {d['delta_non_it_accuracy']:+.3f}, 95% ДИ [{d['delta_non_it_accuracy_ci95'][0]:+.3f}; {d['delta_non_it_accuracy_ci95'][1]:+.3f}]",
                f"- Правило 9.2 (macro-F1 выше и «не IT» не хуже): **{'выполнено' if d['rule_9_2_passed'] else 'не выполнено'}**"]
    first = next(iter(s))
    out += ["", f"## F1 по классам ({first})", "", "| Метка | примеров в test | TP | FP | FN | precision | recall | F1 |", "|---|---|---|---|---|---|---|---|"]
    for r in s[first]["per_class"]:
        out.append(f"| {r['label']} | {r['support']} | {r['tp']} | {r['fp']} | {r['fn']} | {r['precision']:.2f} | {r['recall']:.2f} | {r['f1']:.2f} |")
    return "\n".join(out)


def cmd_agreement(args):
    labels = json.load(open(args.labels, encoding="utf8"))
    l2i = {l: i for i, l in enumerate(labels)}
    top, leaf = label_groups(labels)
    a = {r["id"]: r for r in read_jsonl(args.a)}
    b = {r["id"]: r for r in read_jsonl(args.b)}
    ids = sorted(set(a) & set(b))
    A = to_matrix([a[i]["tags"] for i in ids], l2i)
    B = to_matrix([b[i]["tags"] for i in ids], l2i)
    m = scalar_metrics(A, B, top, leaf)
    # каппа Коэна по IT / не IT
    pa, pb = A.any(1), B.any(1)
    po = (pa == pb).mean()
    pe = pa.mean() * pb.mean() + (1 - pa.mean()) * (1 - pb.mean())
    kappa = (po - pe) / (1 - pe) if pe < 1 else 1.0
    disagree = [i for i, x, y in zip(ids, A, B) if (x != y).any()]
    res = {"n": len(ids), "micro_f1_agreement": m["micro_f1"], "exact_agreement": m["exact_match"],
           "kappa_it_vs_non_it": float(kappa), "passed_0_85": bool(m["micro_f1"] >= 0.85),
           "disagreements": disagree}
    print(json.dumps(res, ensure_ascii=False, indent=2))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    e = sub.add_parser("eval")
    e.add_argument("--labels", required=True)
    e.add_argument("--gold", required=True)
    e.add_argument("--pred", action="append", help="имя=путь.jsonl")
    e.add_argument("--logits", action="append", help="имя=путь.npy (логиты, порядок как в gold)")
    e.add_argument("--thresholds")
    e.add_argument("--baseline")
    e.add_argument("--candidate")
    e.add_argument("--boot", type=int, default=N_BOOT)
    e.add_argument("--out", default="report.json")
    e.add_argument("--md")
    e.set_defaults(fn=cmd_eval)
    g = sub.add_parser("agreement")
    g.add_argument("--labels", required=True)
    g.add_argument("--a", required=True)
    g.add_argument("--b", required=True)
    g.set_defaults(fn=cmd_agreement)
    args = ap.parse_args()
    args.fn(args)


if __name__ == "__main__":
    main()
