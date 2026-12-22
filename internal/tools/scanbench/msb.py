"""Convert MaliciousSkillBench's primary.parquet to scanbench samples.

Usage: msb.py primary.parquet source_disjoint.csv samples.jsonl
"""

import csv
import json
import sys

import pyarrow.parquet as pq


def main() -> None:
    source, splits, target = sys.argv[1:]
    with open(splits, encoding="utf-8", newline="") as f:
        split = {row["benchmark_id"]: row["split"] for row in csv.DictReader(f)}
    with open(target, "w", encoding="utf-8") as out:
        for row in pq.read_table(source).to_pylist():
            groups = [
                f"source:{row['source_name']}",
                # The benchmark's Source-Disjoint protocol: rules are developed
                # on train and validation only; test is for reporting.
                f"split:{split[row['benchmark_id']]}",
            ]
            groups += [f"attack:{c}" for c in row["attack_category_codes"] or []]
            sample = {
                "id": row["benchmark_id"],
                "malicious": str(row["label"]) == "1",
                "text": row["skill_text"] or row["public_skill_text"],
                "groups": groups,
            }
            out.write(json.dumps(sample, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    main()
