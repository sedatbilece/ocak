# İyileştirme önerileri (araştırma notu, 02.12.2026)

Durum: **öneri**, hiçbiri uygulanmadı ya da ölçülmedi. Uygulanan her madde ölçümüyle birlikte `KARARLAR.md`'ye
taşınır. Koddaki üç tespit doğrulandı (aşağıda ✓); dış kaynaklı iddialar denemeden önce açılıp doğrulanmalı.

Çıkış noktası: 7.3 yerel doğrulamasında (qwen35-coder, 16 × 3) 32K'daki tek hata `multi-file-rename` oldu:
`edit` "old text not found" → yeniden okuma → tekrar koruması durdurdu.

## Koddaki tespitler

- ✓ `edit` eşleşme bulamayınca ipucu vermiyor: yalnız "old text not found … Read the file" (`internal/tools/files.go:317`).
  En yakın bölge ya da "zaten uygulanmış" bilgisi yok, model yeniden okumaya gidiyor.
- ✓ Tekrar koruması uyarısız: aynı çağrı 3. kez gelince doğrudan durur (`internal/agent/loop.go:322`).
- ✓ Ollama'ya örnekleme olarak yalnız `temperature` gidiyor (`internal/provider/ollama/client.go`); `top_k`/`top_p` Modelfile'a kalıyor.

## Harness

| No | Öneri | Efor | Hedeflediği sorun | Ölçüm | Bütçe |
|---|---|---|---|---|---|
| H1 | `edit` bulamayınca: `new` dosyada varsa ve `old` yoksa "already applied"; `old` oturumda dokunulan başka dosyadaysa onu söyle; yoksa `old`'un ilk/son satırına en benzeyen bölgeyi satır numarası + ±3 satır (≤ ~15 satır) ile sonuca ekle (Aider'in "Did you mean…" ipucu, OpenCode'un blok çapa/Levenshtein yedekleri) | S | `multi-file-rename` hatası, 5b `multiedit` döngüsü | `OCAK_EVAL_SET=hard OCAK_EVAL_ONLY=multi-file-rename OCAK_EVAL_RUNS=10`, sonra `all` | yok (araç sonucu) |
| H2 | Tekrarda önce uyar: 2. tekrarda çağrıyı çalıştır, sonuca "same call as step N; act on it instead of repeating" notu ekle, durmayı bir sonrakine kaydır; kısaltılmış bir okumanın yeniden yapılması tekrar sayılmasın | S | "hepsini oku → kısalt → yeniden oku → dur" döngüsü (açık konu 2) | `TestEvalTodoLongTask` 6K/12K, `-run Session`; durdurma sayısı | yok |
| H3 | Bayat çıktıyı önce kısalt: `shrinkToolOutputs` önce sonradan düzenlenmiş dosyaların okumalarını, sonra aynı dosyanın daha yeni okuması olanları kısaltsın; düzenlenmemiş dosyanın son okuması en son gitsin | M | açık konu 2 | H2 ile aynı + en büyük prompt, compaction sayısı | yok |
| H4 | Tek yeniden deneme: Ollama akışı qwen3.5 parser hatası (`XML syntax error … </parameter>`) ya da EOF ile kesilirse, veya ilk token ~60 sn gelmezse isteği bir kez daha gönder (bulutta 3 deneme zaten var) | S | açık konu 3 (parser hatası sıklığı ölçülmedi), 240 sn boş cevap | base × 5; parser hatası sayısı | yok |
| H5 | Eval'e süreç sayıları: "not found" / "matches N places" hataları, aynı dosyanın yeniden okunması, tekrar durdurmaları, nudge, `todo` çağrıları; 5 dosyalı ve yorum satırlı rename varyantı (gerekirse 8K) | S | temel set tavanda (30/30), fark süreçte görünür | `RUNS ≥ 5` | yok |
| H6 | Yerelde `todo` A/B: varsayılan setten çıkar (çok adımlı istekte ocak listeyi kendisi önersin) ya da yerini `pdf`'e ver (`pdf` açıkken ilk istem 1.901 token) | S | qwen35-coder `todo`'yu hiç çağırmıyor (açık konu 1) | `TestEvalTodoLongTask`, `OCAK_EVAL_SET=all` | **açıklama bütçesinde yer açar**; prompt'taki todo satırı da değişir |
| H7 | Yarım yeniden adlandırmada klasör çapında bildirim: kaldırılan ad başka dosyalarda geçiyorsa "fetchUser still in handler.go:7, admin.go:5" (`leftover.go` şu an yalnız aynı dosya) | S | 5b: tam temiz rename 2/6 | `multi-file-rename`, oturum testi | yok |

## Model ve sunucu

| No | Öneri | Efor | Not |
|---|---|---|---|
| M1 | `top_k`, `top_p`, `min_p`'yi model profilinden açıkça gönder; başlangıç sıcaklık 0.6, top_p 0.95, top_k 20 (Qwen/Unsloth önerisi), sonra sıcaklık 0.2 / 0.4 / 0.6 taraması | S | Rapora göre Ollama Go runner'ı `repeat/presence/frequency_penalty`'yi yok sayıyor (issue #14493) → tekrar sorunu ayarla değil H2 ile çözülür. OpenRouter vekil ölçümleri farklı örneklemeyle koşuyor. base + hard × 5, yalnız yerel GPU |
| M2 | KV önbelleği: 32K'da `OLLAMA_KV_CACHE_TYPE=f16` vs q8_0 | M | Bu modelde KV küçük (32 katmanın 8'i tam dikkat, ~20 KB/token), f16 ≈ +0,6 GB. Sunucu geneli ayar: başka ölçüm koşarken değiştirme. hard + oturum × 5 |
| M3 | Aynı boyutta daha iyi nicemleme: Unsloth UD-Q4_K_XL; Q5_K_M 32K'da 8 GB'a sınırda | M | `/model` panelinin VRAM tahmini sığıp sığmadığını gösterir. Tüm set × 3 + tok/s |
| M4 | Aday modeller: gpt-oss-20b, OmniCoder-9B (Qwen3.6-35B-A3B güvenilir ama çok yavaş) | M | Tek topluluk ölçümüne dayanıyor (4060 Ti 8 GB); ocak eval'iyle doğrula. gpt-oss için `tool_mode` ve `think` ayrıca bakılmalı |
| M5 | `num_batch` 512 → 1024/2048 | S | Yalnız ilk token süresi (`prompt_eval_duration`), doğruluğu etkilemez; düşük öncelik |

**Şimdilik önerilmeyenler:** gramerle kısıtlı çıktı (Ollama `format` araç çağrısıyla birlikte çalışmıyor; GBNF
llama-server ister), spekülatif kodlama (Ollama'da yok), thinking (süreyi katlıyor), LoRA/ince ayar (önce harness'teki
ucuz işler; `OCAK_EVAL_KEEP` izleri birikince Unsloth QLoRA düşünülebilir, 8 GB'ta 9B sınırda).

## Önerilen sıra

1. H1 → 2. H2 → 3. H4 → 4. H5 → 5. M1 → 6. H3 → 7. H6 + H7 → 8. M4 + M2.
Prompt/açıklama bütçesine yalnız H6 dokunuyor (yer açarak); system prompt sabit kalıyor.

## Kaynaklar (doğrulanmadı)

- Ollama penalty/parser: https://github.com/ollama/ollama/issues/14493
- Qwen3.5 örnekleme: https://unsloth.ai/docs/models/qwen3.5.md , https://glukhov.org/llm-performance/benchmarks/agentic-inference-parameters-reference/
- 4060 Ti 8 GB ajan ölçümü: https://huggingface.co/datasets/witcheer/local-agentic-coding-bench-8gb-vram-2026-05
- KV nicemleme: https://localbench.substack.com/p/kv-cache-quantization-benchmark , https://github.com/ggml-org/llama.cpp/issues/21385
- Aider eşleşme hatası ipucu: https://aider.chat/docs/troubleshooting/edit-errors.html , https://github.com/aider-ai/aider/issues/4716
- SWE-agent ACI: https://arxiv.org/abs/2405.15793 , https://princeton-nlp.github.io/SWE-agent/background/aci
- OpenCode edit yedekleri (blok çapa/Levenshtein): bellekten, kaynak dosyası doğrulanamadı.
