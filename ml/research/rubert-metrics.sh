#!/usr/bin/env bash
# Полный прогон метрик RuBERT + Rules (без Laya) на проверочной выборке.
#
#   bash ml/research/rubert-metrics.sh <release_dir> <gold.jsonl> <out_dir>
#
# release_dir — папка release из Colab (MyDrive/podborpro/bert/out/release):
#   model_quantized.onnx (или model.onnx), model_labels.json, routing.json, thresholds.json
# Метрики считаются дважды: на всём gold и на gold_clean (без вакансий, попавших в обучение).
# Итог в out_dir: metrics_<gold|gold_clean>.{md,json}, *_errors.jsonl, latency.json.
set -euo pipefail

REL=$(cd "$1" && pwd); GOLD=$(cd "$(dirname "$2")" && pwd)/$(basename "$2"); OUT=$(mkdir -p "$3" && cd "$3" && pwd)
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
EVAL=${EVAL:-$ROOT/scraper/rubert_integration/eval_metrics_improved_no_laya.py}
MODEL=$REL/model_quantized.onnx; [ -f "$MODEL" ] || MODEL=$REL/model.onnx
for f in model_labels.json routing.json thresholds.json; do [ -f "$REL/$f" ] || { echo "нет $REL/$f" >&2; exit 1; }; done

(cd "$ROOT/ml" && node research/rubert-eval-prep.ts --gold "$GOLD" --train research/bert/labeled.jsonl \
  --routing "$REL/routing.json" --out "$OUT")

python3 "$ROOT/ml/research/rubert_onnx_logits.py" --model "$MODEL" --model-labels "$REL/model_labels.json" \
  --inputs "$OUT/inputs.jsonl" --out "$OUT" ${TOKENIZER:+--tokenizer "$TOKENIZER"}

for name in gold gold_clean; do
  g=$GOLD; [ $name = gold_clean ] && g=$OUT/gold_clean.jsonl
  python3 "$EVAL" eval \
    --labels "$ROOT/ml/research/bert/labels.json" \
    --model-labels "$REL/model_labels.json" --thresholds "$REL/thresholds.json" --routing "$REL/routing.json" \
    --gold "$g" \
    --logits rubert_only="$OUT/logits.npy" --logits-ids "$OUT/logits_ids.jsonl" \
    --rules-pred "$OUT/pred_rules.jsonl" --hybrid-from rubert_only \
    --pred rules_only="$OUT/pred_rules_only.jsonl" \
    --baseline rubert_only --candidate rubert_rules_hybrid \
    --boot "${BOOT:-2000}" \
    --out "$OUT/metrics_$name.json" --md "$OUT/metrics_$name.md" --errors "$OUT/metrics_${name}_errors.jsonl"
done
echo "готово: $OUT/metrics_gold_clean.md"
