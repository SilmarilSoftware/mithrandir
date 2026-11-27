"""Writes reference.json: all-MiniLM-L6-v2 vectors for a few fixed texts.

The vectors come from a runtime independent of Mithrandir's: ONNX Runtime and
Hugging Face tokenizers in Python, on the same model.onnx and tokenizer.json
that `make model` fetches into models/all-minilm-l6-v2, with sentence-transformers' recipe:
truncate to 256 tokens, mean-pool over the attention mask, L2-normalize.

    python3 -m venv /tmp/refenv
    /tmp/refenv/bin/pip install onnxruntime tokenizers numpy
    /tmp/refenv/bin/python testdata/embeddings/builtin/reference.py
"""

import json
import pathlib

import numpy as np
import onnxruntime
from tokenizers import Tokenizer

here = pathlib.Path(__file__).parent
model_dir = here.parents[2] / "models" / "all-minilm-l6-v2"

texts = [
    "This is an example sentence",
    "Each sentence is converted",
    "a silent comedy about a runaway train",
    "Title: The General (1926)\nGenres: Action, Comedy\nDirectors: Buster Keaton, Clyde Bruckman\n"
    "Actors: Buster Keaton, Marion Mack, Glen Cavender\nStudio: United Artists\n"
    "Summary: A Southern railroad engineer chases the Union spies who stole his locomotive, "
    "with his sweetheart still aboard.",
    # Longer than 256 tokens, so the reference shows the truncation.
    " ".join(["A projectionist dreams of being a detective and walks into the film on the screen."] * 25),
]

tok = Tokenizer.from_file(str(model_dir / "tokenizer.json"))
tok.no_padding()
tok.enable_truncation(max_length=256)
session = onnxruntime.InferenceSession(str(model_dir / "model.onnx"))

vectors = []
for text in texts:
    enc = tok.encode(text)
    ids = np.array([enc.ids], dtype=np.int64)
    mask = np.array([enc.attention_mask], dtype=np.int64)
    types = np.array([enc.type_ids], dtype=np.int64)
    hidden = session.run(None, {"input_ids": ids, "attention_mask": mask, "token_type_ids": types})[0]
    pooled = (hidden * mask[..., None]).sum(axis=1) / mask.sum(axis=1, keepdims=True)
    vec = pooled[0] / np.linalg.norm(pooled[0])
    vectors.append({"text": text, "tokens": len(enc.ids), "vector": [round(float(x), 7) for x in vec]})

lines = ",\n".join(json.dumps(v, ensure_ascii=False) for v in vectors)
(here / "reference.json").write_text("[\n" + lines + "\n]\n")
