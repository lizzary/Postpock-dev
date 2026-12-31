"""Generate comparison rows with the reference Hugging Face tokenizers wheel."""
import json
import random
import string
import sys
from pathlib import Path

from tokenizers import Tokenizer

directory, kind, name = sys.argv[1:]
large = name == "siglip2_large"
path = Path(directory) / ("textual/tokenizer.json" if large else "tokenizer.json")
tokenizer = Tokenizer.from_file(str(path))
tokenizer.no_padding()
tokenizer.no_truncation()

def tokens(text):
    if kind == "text":
        return tokenizer.encode(" ".join(text.split()), add_special_tokens=False).ids
    if name.startswith("fgclip2_"):
        text = text.strip().lower()
        tokenizer.no_padding()
        tokenizer.no_truncation()
        length = 64 if len(tokenizer.encode(text).ids) <= 64 else 196
        tokenizer.enable_truncation(max_length=length)
        tokenizer.enable_padding(length=length, pad_id=0, pad_token="<pad>")
        return tokenizer.encode(text).ids
    text = text.lower()
    if large:
        text = " ".join(text.split()).translate(str.maketrans("", "", string.punctuation))
    ids = tokenizer.encode(text, add_special_tokens=False).ids[:63]
    ids.append(tokenizer.token_to_id("<eos>"))
    return ids + [tokenizer.token_to_id("<pad>")] * (64 - len(ids))

words = [
    "夜幕降临", "茶与咖啡", "北京", "春天的雪", "中英日 mixed",
    "遠くの山", "この写真", "東京タワー", "こんにちは", "うみねこ",
    "안녕하세요", "푸른 하늘", "바람", "2026-12-28", "１２０", "🌙",
    "PostPock", "café", "o'clock", "It's", "a BLUE bird", "秋🍂",
    "こんにちは。", "123.45", "一二三!", "漢字", "English", "βeta",
]
separators = [" ", "  ", "\t", "\n", "\u3000", "", "、", " / ", "，"]
rng = random.Random(7)
rows = []
for _ in range(900):
    text = "".join(rng.choice(words) + rng.choice(separators) for _ in range(rng.randint(1, 20)))
    rows.append({"text": text, "ids": tokens(text)})
json.dump(rows, sys.stdout, separators=(",", ":"))
