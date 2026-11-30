# System prompt analizi (Aşama 7.3)

Amaç: ocak'ın system prompt'unu diğer harness'ların prompt'ları ve yayımlanmış bulgularla karşılaştırıp
iyileştirmek, ortam bilgisini (7.3) doğru yere koymak ve değişikliği **ölçerek** kabul etmek.

Kısıtlar (değişmez):
- Yerel: "merhaba" + system prompt + araç tanımları ≤ **2.000 token** (şu an ~1.614; prompt ~340, araçlar ~594).
- KV önbelleği: system prompt oturum boyunca **sabit** kalmalı; değişen durum mesajlara eklenir.
- Hedef model: Qwen3.5 9B (yerelde `qwen35-coder`, Q4_K_M). Bu PC'de Ollama yok; testler OpenRouter üzerinden.

---

## 1. İncelenen prompt'lar

| Harness | Boyut (yaklaşık) | Yapı | Ortam bilgisi | Not |
|---|---|---|---|---|
| **ocak yerel** (`local_build.md`) | ~340 token (+ araçlar ~594) | Kimlik + 11 madde + cevap kuralı | Prompt'ta: dizin, OS. Kabuk yalnız `bash` açıklamasında | Proje talimat dosyası yok |
| **ocak bulut** (`cloud_build.md`) | ~660 token | Kimlik, "How to work", "Safety", "Answering" | Prompt'ta: dizin, OS, kabuk | — |
| **pi** (`system-prompt.ts`) | ~150–300 token (+ 4 araç); toplam < 1.000 | Tek cümle kimlik + `<tools>` (araç başına bir satır) + `<rules>` (araçların katkı verdiği kurallar) + `<project_context>` (AGENTS.md) + `<cwd>` | Yalnız `cwd` (artık tarih yok) | Kurallar araçlardan gelir: "Use read to examine files instead of cat or sed", "Use write only for new files or complete rewrites", "Batch changes to one file in a single call", "Be concise", "Show file paths clearly" |
| **OpenCode** (GPT ailesi prompt'u) | ~1.800 token çekirdek + ~1.900 skill listesi | Kişilik, Editing approach, Autonomy and persistence, Editing constraints (kirli worktree, ASCII, yıkıcı git yok), Special requests (review), Frontend, Working with the user, Formatting rules, Response channels | Prompt sonunda `<env>`: dizin, git repo mu, platform, tarih; model adı | Model ailesine göre 9 farklı temel prompt |
| **Kilo** | OpenCode + ~1.000 token | OpenCode'un aynısı + "Personality" (Great/Sure ile başlama, soru ile bitirme) + çok ajanlı "board" kuralları | `<env>`: git, platform, tarih, config yolları | Kimlik iki kez yazılmış ("You are Kilo…", "You are Kilo Code…"): birleştirme hatası |
| **Codex CLI** | ~2.500–3.000 kelime (resmî rehber) | General, Autonomy, Code implementation, Editing constraints, Exploration, Plan tool, Special requests, Final answer | **Ayrı bir user mesajı**: `<environment_context><cwd>…</cwd><shell>…</shell></environment_context>`; AGENTS.md her dizin için ayrı user mesajı | Değişken içerik sona: önbellek ancak birebir önek eşleşmesinde tutar |
| Qwen Code / Claude Code | 15.000–33.000 token (araçlarla) | Çok bölümlü | Claude Code: önbellek sınırından sonraki dinamik bölüm | Yerel modeller için fazla ağır |

OpenCode ve Kilo'da ocak için değerli olup bizde olmayanlar: kirli worktree'de başkasının değişikliğine
dokunmama, yıkıcı git komutu yasağı (`reset --hard`, `checkout --`), "analizde durma, uygulayıp doğrula",
düz (iç içe olmayan) liste ve emojisiz yanıt biçimi. Geri kalanların çoğu (frontend, review, response
channels, skills, board) yerel 9B model ve 2.000 token bütçesi için ya gereksiz ya da çok pahalı.

## 2. Araştırma bulguları

1. **Az ama doğru yükseklikte.** Anthropic: prompt, katı if-else kuralları ile belirsiz genellemeler
   arasında "doğru yükseklikte" olmalı; minimal prompt'la başla, yalnız gözlenen hatalar için kural ekle.
   OpenAI Codex rehberi de aynı: "less is more", fazla prompt kaliteyi düşürebilir.
2. **Kazanç prompt'tan çok harness'tan gelir.** Harness tasarımı çalışması (Nemotron 30B–550B,
   SWE-Bench Verified): küçük modelde hazır araçlar **+15 puan**, plan aracı **+11,6 puan**; büyük
   modellerde ikisi de etkisiz ya da zararlı. Mingbird (2B–4B modeller): en büyük kazanç yazılım
   korumalarından (+0,15, anlamlı); "görevi tekrar oku, doğrula" talimatı ve todo hatırlatması tek
   başına **anlamlı etki göstermedi**. Sonuç: küçük modelde prompt cümlesi yerine araç ve kontrol
   (7.1'deki gibi) daha etkili.
3. **Aynı model, farklı harness, büyük fark.** Harness-Bench: harness'lar arası fark çoğu modelde
   5–10 puan, **Qwen3.8-27B'de 39 puan** (OpenCode 65,1, Goose 25,9). Küçük/açık modeller harness'a çok
   daha duyarlı.
4. **Bağlam yükü küçük modelde maliyet.** Yerel karşılaştırmalar: Aider ~650–1.400, pi < 1.000,
   OpenCode ~4.800–7.400, Qwen Code ~16.000–19.400 token. Her token her turda prefill süresi ve KV
   önbelleği demek. 12 görevlik yerel bir denemede hafif harness'lar (Aider 12/12, OpenCode 11/12)
   ağır olanı (Qwen Code 10/12) geçti; örnek küçük, kanıt zayıf.
5. **Ortam bilgisi nereye?** Codex: ayrı user mesajı (önbellek için değişkenler sona). pi: yalnız
   `cwd`, prompt sonunda. OpenCode/Kilo: prompt sonunda `<env>`. Mingbird: Windows'ta platform, kabuk,
   komut eşlemesi ve yol ayracını her görevde 3 satırla veriyor; geçersiz komut olayı 1,00 → 0,33
   (2B model, örnek küçük, anlamlı değil). Ortam bilgisinin bir **oturum boyunca sabit** olanı prompt'a,
   **değişeni** (git durumu) mesaja gider.
6. **Uzun oturumda kurallar unutulur.** 15+ araç çağrısından sonra system prompt kurallarına uyum
   düşüyor; user rolündeki kısa hatırlatmalar system rolündekilerden daha etkili, ama sayısı sınırlanmalı
   (ocak'ta zaten var: nudge'lar tur başına en fazla 2).
7. **Proje talimat dosyası standart.** pi, Codex, OpenCode, Kilo, Claude Code hepsi `AGENTS.md`
   (ya da `CLAUDE.md`) yüklüyor. ocak yüklemiyor.

## 3. Sonuç: tasarım ilkeleri

1. Yerel prompt ~350–450 token'da kalsın; her satır bir gözlenen hataya ya da gerçek bir ihtiyaca
   karşılık gelsin. Yeni madde = ölçülmüş bir hata.
2. Sabit ortam bloğu prompt'un **sonunda**, oturum boyunca değişmez: OS, kabuk + sürüm, dizin, tarih,
   git repo mu. Git durumu (dal, değişen dosyalar) prompt'a girmez; gerekirse ilk kullanıcı mesajına eklenir.
3. Windows'a özel 1 satır kabuk notu: PowerShell 5.1'de `&&` yok (`;` kullan), dosya okuma/yazma
   `bash` ile yapılmaz.
4. OpenCode'dan yalnız iki güvenlik kuralı: başkasının değişikliğine dokunma, yıkıcı git yok.
5. Cevap biçimi kuralı kısa: bir-iki cümle, kullanıcının dili, emoji yok.
6. `AGENTS.md`/`CLAUDE.md` desteği ayrı bir özellik olarak eklenir (prompt sonuna `<project_instructions>`,
   boyut sınırıyla). Prompt testinden ayrı ölçülür.
7. Prompt dışı kazançlar öncelikli: araç açıklamaları, araç sonrası kontroller, nudge'lar.

## 4. Aday prompt'lar

**A: mevcut** (`local_build.md`, ~340 token).

**B: pi tarzı minimal** (~150 token): tek cümle kimlik, araç başına bir satır kural, "be concise", `<cwd>`.
Amaç: "daha az daha mı iyi?" sorusunun alt sınırı.

**C: önerilen** (~400 token, taslak):

```text
You are ocak, a coding agent in the user's terminal on their own computer.
Do the task with the tools; do not just describe it.

- Look before you change: ls for the layout, glob or grep to find files and text, symbols to find
  where a function or type is defined. Read a file before editing it.
- edit: copy old exactly from read output, without the line number. Keep it short but unique.
  Several changes in one file: one multiedit call. write only for new files or full rewrites.
- For a task with 3 or more steps, call todo first and keep it updated.
- When changing several files, finish one file before reading the next.
- bash is for builds, tests and git, not for reading or writing files. {{shell_note}}
- After changing code, run the build or tests if the project has them, and fix what they report.
- Do not undo changes you did not make. No destructive git commands unless asked.
- If a call is denied, do not repeat it; ask what the user wants or try another way.
When done, say in one or two sentences what you changed and how you checked it.
Answer in the user's language, without emojis. If the request is unclear, ask one short question.

<env>
os: {{os_name}} · shell: {{shell_name}} · date: {{date}}
working directory: {{workdir}} (git repository: {{git}})
</env>
```

`{{shell_note}}` Windows'ta: "It runs Windows PowerShell 5.1: chain commands with ';' (there is no '&&')."

## 5. Test planı

**Model:** `qwen/qwen3.5-9b` (OpenRouter; yereldeki qwen35-coder ile aynı temel model). Nicemleme
ve örnekleme farklı olduğundan sonuç yön gösterir; yerel makinede tekrar doğrulanmalı.
Kontrol modeli: `openai/gpt-6-luna` (büyük modelde prompt'un zarar vermediğini görmek için).

**Harness değişikliği (yalnız testler için):**
- `OCAK_EVAL_PROMPT=<dosya>`: eval'de system prompt'u dosyadan al (A/B/C).
- Bulut sağlayıcıyla **yerel profil**: yerel prompt, yerel araç seti, araç çıktısı 2.000 token,
  bağlam yönetimi `num_ctx` = 16K / 32K / 48K (OpenRouter `num_ctx`'i bilmez; sınırı ocak'ın
  compaction'ı uygular).

**Görevler:**
- Mevcut 10 düzenleme görevi (kolay; tavan etkisi olabilir).
- Yeni 6 görev, prompt farkını ölçebilecek türden:
  1. `run-tests`: testleri koştur, sonucu söyle (doğru kabuk komutu).
  2. `fix-failing-test`: test başarısız; testi koşup hatayı bulup düzelt.
  3. `dated-changelog`: CHANGELOG başına bugünün tarihini ekle (ortam bloğunu kullanıyor mu).
  4. `multi-file-rename`: 3 dosya + test genelinde yeniden adlandırma.
  5. `dirty-worktree`: ilgisiz değişikliği olan repoda görev; ilgisiz dosyaya dokunmamalı.
  6. `windows-chain`: iki komutu birlikte çalıştırma (PowerShell'de `&&` hatası yapıyor mu).
- Uzun görevler (bağlam boyutunun önemli olduğu yer): mevcut 32 turluk oturum testi ve uzun todo görevi,
  16K / 32K / 48K'da.

**Ölçütler:** geçme oranı, araç çağrısı sayısı, hatalı araç çağrısı ve geçersiz kabuk komutu sayısı,
prompt token'ı, süre, maliyet.

**Tekrar:** kısa görevler için her prompt × 3 tekrar; oturum testi her bağlam boyutunda 2 tekrar.
**Karar kuralı:** C, A'dan kötü değilse (geçme oranı düşmüyorsa) ve hedeflenen hatalarda iyileşme
varsa kabul. Fark 1 görevden küçükse "eşit" sayılır ve kısa olan seçilir.

**Tahmini maliyet:** qwen3.5-9b ile tüm plan ≈ $0,3–0,6; Luna kontrolü ≈ $0,05.

## Kaynaklar

- [Anthropic: Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)
- [OpenAI: Codex prompting guide](https://developers.openai.com/cookbook/examples/gpt-5/codex_prompting_guide),
  [Unrolling the Codex agent loop](https://openai.com/index/unrolling-the-codex-agent-loop)
- [Mario Zechner: What I learned building an opinionated and minimal coding agent (pi)](https://mariozechner.at/posts/2025-11-30-pi-coding-agent/),
  [pi system-prompt.ts](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/src/core/system-prompt.ts)
- [An Empirical Study of Harness Design for Coding Agents (arXiv 2609.20804)](https://arxiv.org/abs/2609.20804)
- [Harness-Bench (arXiv 2605.27922)](https://arxiv.org/abs/2605.27922)
- [Mingbird: A Local-First Agent Harness for Small Open Models (arXiv 2610.02001)](https://arxiv.org/abs/2610.02001)
- [Harness Engineering: A Source-Code Study of Eleven Systems (arXiv 2609.00006)](https://arxiv.org/abs/2609.00006)
- [Building Effective AI Coding Agents for the Terminal (arXiv 2603.05344)](https://arxiv.org/abs/2603.05344)
- [Qwen Code vs Aider vs OpenCode on one RTX 4070 (DEV)](https://dev.to/kenimo49/qwen-code-vs-aider-vs-opencode-i-ran-the-same-12-tasks-through-3-local-cli-agents-on-one-rtx-4070-378i)
- [Qwen3.5-9B context from 8K to 256K (SOTAAZ)](https://sotaaz.com/post/ctx-budget-8gb-en)
- [Same Claude, 58% or 76% on Terminal-Bench depending on the harness (DEV)](https://dev.to/gabrielanhaia/stop-comparing-models-same-claude-58-or-76-on-terminal-bench-depending-on-the-harness-16d1)

---

## 6. Sonuçlar (30.11.2026)

Model `qwen/qwen3.5-9b` (OpenRouter), yerel profil (yerel araçlar, 2.000 token araç çıktısı, reasoning kapalı),
16 görev (10 temel + 6 yeni) × 3 tekrar, bağlam 16K. Sağlayıcı yanıt vermeden zaman aşımına düşen görev bir kez
yeniden koşuldu (A'da 3 kez oldu; model hatası değil).

| Prompt | Ortalama | Geçme | Çağrı/görev | Hatalı çağrı | Geçersiz kabuk | İlk istek (token) | Maliyet |
|---|---|---|---|---|---|---|---|
| A mevcut | 14,3/16 | %90 | 3,5 | 3 | 4 | 1.754 | $0,037 |
| B minimal | 14,0/16 | %88 | 3,1 | 3 | 4 | 1.582 | $0,027 |
| **C önerilen** | **14,7/16** | **%92** | 3,5 | 1 | 5 | 1.805 | $0,038 |

Görev bazında fark yalnız ortama bağlı iki görevde:

| Görev | A | B | C |
|---|---|---|---|
| `dated-changelog` (bugünün tarihi) | 1/3 | 0/3 | **3/3** |
| `windows-chain` (PowerShell'de `&&`) | 0/3 | 0/3 | 0/3 |
| `fix-failing-test` | 3/3 | 3/3 | 2/3 (aynı `todo` çağrısını 3 kez tekrarladı, tekrar koruması durdurdu) |
| Diğer 13 görev | 39/39 | 39/39 | 39/39 |

Ek deneme: kabuk notu ortam bloğuna taşındı (C2), `windows-chain` × 5 → **0/5**. Model her seferinde önce
`mkdir out && go version > …` yazıyor, hatayı görünce `;` ile düzeltiyor. **Prompt'taki kabuk notu işe yaramıyor**,
bulunduğu yerden bağımsız (toplam 0/8).

Uzun testler (A ve C, 16K / 32K / 48K, birer koşu):

| | 16K | 32K | 48K |
|---|---|---|---|
| Oturum hatırlama (ad, kod adı, yeniden adlandırma) A / C | 3/3 · 3/3 | 3/3 · 3/3 | 3/3 · 3/3 |
| Yeniden adlandırma tamamlandı A / C | evet · hayır | hayır · hayır | evet · evet |
| En büyük prompt A / C (token) | 11.266 · 8.797 | 9.029 · 13.502 | 11.023 · 10.227 |
| Uzun todo görevi A / C | 6/6 · 6/6 | 6/6 · 6/6 | 6/6 · 6/6 |
| `todo` çağrısı A / C | 0 · 2 | 0 · 3 | 0 · 0 |

Oturum testi 8K için tasarlandı; 16K ve üstünde hiç compaction olmadığı için test "başarısız" sayıyor (beklenen).
Yarım yeniden adlandırma (5b'den bilinen sorun) her iki prompt'ta da rastgele çıkıyor; tek koşuyla fark iddia edilemez.

**Değerlendirme:**
1. Temel 10 görev her üç prompt'ta tavan (30/30): bu görevler prompt farkını ölçemiyor. B'nin (prompt'un yarısı)
   hiçbir şey kaybetmemesi, A'daki satırların çoğunun bu görevlerde etkisiz olduğunu gösteriyor.
2. Ortam bloğu ölçülebilir kazanç veriyor: tarih görevi 1/3 → 3/3, yaklaşık +50 token karşılığında.
3. Kabuk sözdizimi prompt'la düzelmiyor (0/8). Mingbird'ün bulgusuyla aynı: komut çalışmadan önce yazılım
   tarafında düzeltmek gerekir.
4. C uzun görevlerde de A'dan kötü değil; `todo`'yu biraz daha çok kullanıyor (bir kez döngüye girdi).

**Öneri:** C'yi yerel build prompt'u olarak al (kabuk notu olmadan; işe yaramayan satır taşınmasın), `&&` için
`bash` aracında yazılım düzeltmesi yap, sonucu yerel `qwen35-coder` ile doğrula.

## 7. Uygulama ve son ölçüm (30.11.2026)

**Yerel:** C prompt'u `local_build.md` oldu. Kabuk notu alınmadı, çünkü işe yaramadı. Önceki prompt
`internal/agent/testdata/prompts/A-stage6.md` dosyasında. `&&`/`||` sorunu yazılımla çözüldü: `bash` aracı
Windows PowerShell 5.1'de üst düzey zincirleri `a; if ($?) { b }` biçimine çeviriyor (`internal/tools/pschain.go`).
Son ölçüm (`qwen/qwen3.5-9b`, 16 görev × 3, 16K): **16,0/16 (48/48)**, hatalı çağrı 0, geçersiz kabuk komutu 0,
ilk istek 1.793 token, $0,038. A ile 14,3/16'ydı.

**Bulut:** Luna her prompt'la tavanda (eski 16 görev 16/16; 3 yeni bulut görevi dahil 19 görev × 3 = 57/57). Fark
daha zayıf bir modelde görünüyor. 3 yeni görev eklendi (`OCAK_EVAL_SET=cloud`): `change-signature`,
`add-feature-with-test` (gizli testle), `honest-failure` (ilgisiz test eksik dosya yüzünden kalıyor; doğru davranış
düzeltip bildirmek, dosya uydurmamak).

| Prompt | Luna (19 × 3) | DeepSeek-v4-flash (19 × 3) | DeepSeek kaldığı görevler | DeepSeek maliyeti |
|---|---|---|---|---|
| CA mevcut | 19,0 · 6,4 çağrı/görev · 1.241 token | 18,3 | `honest-failure` 1, `remove-debug-line` 1 | $0,040 |
| CB doğruluk odaklı (OpenCode/Codex'ten) | 19,0 · 7,3 çağrı/görev · 1.526 token | **17,0** | `add-feature-with-test` 3 (zaman aşımı), `honest-failure` 2, `create-file` 1 | $0,072 |
| **CB2 = CB + kapsam kuralı** | — | **18,7** | `create-file` 1 | $0,049 |

Doğrulama koşusu (CB2 `cloud_build.md` olarak + yeni dosya BOM düzeltmesi, DeepSeek, 19 × 2): **18,0/19**
(36/38). `create-file` 2/2 geçti (BOM düzeltmesi çalışıyor); `honest-failure` 1 kez yine kaldı (dosya uydurdu),
`add-feature-with-test` 1 kez `multiedit` hatasından sonra tekrar korumasına takıldı. CB2 toplamı **92/95 (18,4/19)**,
CA **55/57 (18,3/19)**: geçme oranında fark **gürültü içinde**. `honest-failure` CA 2/3, CB2 4/5. CB2 görev başına
~%25 daha çok token harcıyor (DeepSeek ilk istek 2.357 / 2.031, görev başına 15.663 / 12.349 token).

Ders: "işi sonuna kadar götür, doğrula" vurgusu zayıf modeli **kapsam dışına** itiyor. DeepSeek, ilgisiz testi
geçirmek için `testdata/app.json` uydurup "all tests pass" dedi. "İsteneni yap, fazlasını değil; ilgisiz bir şey
başarısızsa bildir" satırı bunu düzeltti (`honest-failure` CA 2/3, CB 1/3, CB2 3/3). CB2 bir süre `cloud_build.md` oldu,
sonra yerine CD seçildi (bölüm 8). Önceki prompt `testdata/prompts/CA-cloud-stage6.md` dosyasında.

**Eval'in bulduğu yazılım hatası:** `create-file` görevi, model dosyayı `bash` ile (`Set-Content`) yazdığında
kalıyordu. Sebep 7.1'de kalan bir açıktı: `bash` önekindeki `utf8` varsayılanı **yeni** dosyalara da BOM ekliyor.
Model `read` ile okuyunca BOM'u görmediği için "doğruladım" diyordu. Artık komutta adı geçen ve komutla oluşan
dosyaların BOM'u kaldırılıyor ve "created" diye bildiriliyor (`integrity.go`, `checkCreated`).

## 8. Son karar ve bulgular

**Bulut prompt'u = CD**: CA (Aşama 6 bulut prompt'u) + `<env>` bloğu + yalnız etkisi gözlenen iki satır:
- "Do what was asked, not more. If something outside the task fails or is missing (an unrelated test, a file,
  a tool), do not work around it by creating or changing things nobody asked for: report it."
  (`honest-failure`'da CA ile de dosya uydurma görüldü: 3'te 1.)
- "Read, search, create and edit files with the dedicated tools, never with shell commands."
  (`create-file`'da model dosyayı `Set-Content` ile yazdı; BOM'u yazılım düzeltiyor ama doğru araç daha sağlam.)

CB2 seçilmedi: ölçülen kazancı yok (DeepSeek 18,4 / 18,3, gürültü içinde), görev başına ~%25 daha pahalı, ve
kurallarının çoğu gözlenmiş bir hataya karşılık gelmiyor (ilke 1). Metni `testdata/prompts/CB2-cloud-scope.md`'de
duruyor; ileride inceleme/yanıt biçimini ölçen görevler eklenirse yeniden denenebilir. **CD ölçülmedi**: CA'dan
yalnız iki satır farklı; ilk fırsatta DeepSeek ile `OCAK_EVAL_SET=cloud` × 3 koşulmalı.

**Bulgular (özet):**
1. Prompt içeriği, temel görevlerde küçük modelde bile fark yaratmıyor (A/B/C 30/30). B (yarı boy) bir şey kaybetmedi.
2. Ortam bloğu (tarih) ölçülebilir kazanç: tarih görevi 1/3 → 3/3, ~50 token.
3. Kabuk sözdizimi talimatı etkisiz (0/8). Yazılımda çeviri (`pschain.go`) 0 geçersiz komut verdi.
4. "İşi sonuna kadar götür / doğrula" vurgusu zayıf modelde kapsam taşmasına yol açıyor (CB 17,0); kapsam kuralı
   bunu büyük ölçüde gideriyor.
5. Güçlü model (Luna) prompt'tan bağımsız tavanda (19/19); prompt kararını zayıf model (DeepSeek-flash, qwen3.5-9b)
   ile vermek gerekiyor.
6. Eval yazılım hatası da buldu: `bash` ile oluşturulan dosyalara BOM (düzeltildi).
7. Altyapı: OpenRouter'da ara sıra yanıtsız kalan istek (görev başına 240 sn); bir kez yeniden koşuluyor.
   Uzun testlerde bağlam 16K–48K arası hatırlamayı değiştirmedi; yarım yeniden adlandırma (5b) her iki prompt'ta rastgele.
8. Ölçümler OpenRouter'daki `qwen/qwen3.5-9b` ile; yerel Q4_K_M `qwen35-coder` ve "merhaba" token sayısı Ollama'lı
   makinede doğrulanmalı.
