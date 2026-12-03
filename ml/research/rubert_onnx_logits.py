"""Сырые logits RuBERT (ONNX) для проверочной выборки.

    python ml/research/rubert_onnx_logits.py \
        --model release/model_quantized.onnx --model-labels release/model_labels.json \
        --inputs out/inputs.jsonl --out out/

Токенизация такая же, как в train_rubert_tiny2.ipynb (ячейка 13): AutoTokenizer,
truncation=True, max_length=512, по одной вакансии без паддинга — так паддинг
не влияет на logits (см. открытый вопрос о расхождении ONNX/PyTorch).

Пишет:
  logits.npy           float32 [n, 27] в порядке model_labels.json
  logits_ids.jsonl     {"id": ...} в порядке строк logits.npy
  latency.json         p50/p95/max времени инференса одной вакансии, мс

Зависимости: pip install onnxruntime transformers numpy
"""

from __future__ import annotations

import argparse
import json
import time
from pathlib import Path

import numpy as np


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", required=True, help="model.onnx или model_quantized.onnx")
    ap.add_argument("--model-labels", required=True, help="model_labels.json из релиза (27 меток)")
    ap.add_argument("--inputs", required=True, help="inputs.jsonl из rubert-eval-prep.ts")
    ap.add_argument("--tokenizer", default="cointegrated/rubert-tiny2",
                    help="папка с токенизатором из релиза или имя на HF (дообучение токенизатор не меняет)")
    ap.add_argument("--max-len", type=int, default=512)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()

    import onnxruntime as ort
    from transformers import AutoTokenizer

    model_labels = json.load(open(args.model_labels, encoding="utf-8"))
    rows = [json.loads(line) for line in open(args.inputs, encoding="utf-8") if line.strip()]
    tok = AutoTokenizer.from_pretrained(args.tokenizer)
    sess = ort.InferenceSession(args.model, providers=["CPUExecutionProvider"])
    feeds = [i.name for i in sess.get_inputs()]

    logits, times, truncated = [], [], 0
    for r in rows:
        if len(tok(r["text"], truncation=False)["input_ids"]) > args.max_len:
            truncated += 1
        x = tok(r["text"], truncation=True, max_length=args.max_len, return_tensors="np")
        t0 = time.perf_counter()
        lg = sess.run(None, {k: x[k].astype(np.int64) for k in feeds})[0][0]
        times.append((time.perf_counter() - t0) * 1000)
        logits.append(lg)

    L = np.asarray(logits, dtype=np.float32)
    if L.shape != (len(rows), len(model_labels)):
        raise SystemExit(f"форма logits {L.shape}, ожидалась ({len(rows)}, {len(model_labels)}) по model_labels.json")
    if not np.isfinite(L).all():
        raise SystemExit("в logits есть NaN/inf")

    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    np.save(out / "logits.npy", L)
    with open(out / "logits_ids.jsonl", "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps({"id": r["id"]}, ensure_ascii=False) + "\n")
    ms = np.array(times)
    lat = {
        "model": Path(args.model).name, "n": len(rows),
        "p50_ms": float(np.percentile(ms, 50)), "p95_ms": float(np.percentile(ms, 95)), "max_ms": float(ms.max()),
        "truncated_at_max_len": truncated,
        "model_size_mb": round(Path(args.model).stat().st_size / 1e6, 1),
    }
    json.dump(lat, open(out / "latency.json", "w"), indent=2)
    print(f"logits {L.shape} -> {out}/logits.npy; обрезано по {args.max_len} токенам: {truncated}; "
          f"p50 {lat['p50_ms']:.1f} мс, p95 {lat['p95_ms']:.1f} мс")


if __name__ == "__main__":
    main()
