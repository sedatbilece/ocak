# Araç Adayları

> Tarih: 29.11.2026 · Durum: **seçildi — A, B, C, D, E, F bir sonraki işte yapılacak**
> (bkz. en alttaki "Seçim" bölümü ve `KARARLAR.md`).

## 1. Bugün ocak'ta olan araçlar

| Araç | Ne yapar | Onay |
|---|---|---|
| `read` | Dosyayı satır numaralı okur (varsayılan 200 satır, `offset`/`limit`), klasörü listeler (tek seviye) | Yok (klasör içi) |
| `grep` | Regex ile içerik arar, `include` filtresi, en fazla 100 eşleşme | Yok (klasör içi) |
| `glob` | Desenle dosya bulur (`**/*.go`), en fazla 200 dosya | Yok (klasör içi) |
| `edit` | Metin değiştirir; birebir, yoksa toleranslı eşleşme; `all` | Sorar |
| `write` | Dosya oluşturur / tamamen yazar (var olan dosya önce okunmalı) | Sorar |
| `bash` | PowerShell komutu, 120 sn zaman aşımı, süreç ağacını öldürür | Sorar (salt-okur komutlar sormaz) |

Yerel bütçe: system prompt + araç tanımları ≤ 2.000 token. Bugün qwen35-coder'da "merhaba" + 6 araç
= 1.094 token. **Her yeni araç her istekte ~50–120 token daha** demek; local'de az ve öz araç önemli.

## 2. Diğer harness'lerde olanlar

| Harness | Araçlar | Kaynak |
|---|---|---|
| **opencode** | read (resim/PDF dahil), glob, grep, edit (`replaceAll`), write, patch (yalnız GPT modelleri), shell (`background`, `workdir`), webfetch, websearch, question, skill, subagent, generate_image (deneysel), execute (Code Mode), worktree_*, browser | opencode.ai/docs/tools, 29.11.2026'da okundu |
| **Claude Code** | Read, Write, Edit, MultiEdit, Glob, Grep, Bash (+ arka planda çalıştırma, BashOutput/KillShell), WebFetch, WebSearch, TodoWrite, Task (alt ajan), NotebookEdit, AskUserQuestion, ExitPlanMode | Bilgimden; doğrulanmadı |
| **Codex CLI** | shell, apply_patch, update_plan, view_image, web_search | Bilgimden; doğrulanmadı |
| **Cline** | read_file, write_to_file, replace_in_file, search_files, list_files, list_code_definition_names, execute_command, browser_action, ask_followup_question, attempt_completion, use_mcp_tool | Bilgimden; doğrulanmadı |
| **Crush** (Charm) | view, write, edit, multiedit, bash, glob, grep, ls, fetch, download, sourcegraph, diagnostics (LSP), agent | Bilgimden; doğrulanmadı |
| **Aider** | Araç çağrısı yok; düzenleme formatları (diff/whole/udiff), tree-sitter **repo map**, düzenleme sonrası otomatik lint/test, otomatik git commit | Bilgimden; doğrulanmadı |

## 3. Adaylar

Öncelik: local (8–9B, 48K bağlam) için ne kadar fark yaratacağına göre. ★★★ = güçlü öneri.

### A. `todo` — görev listesi ★★★
- **Ne:** Modelin kendi adım listesini yazıp güncellemesi (`[ ] ... / [x] ...`). Claude Code TodoWrite,
  Codex update_plan. Arayüzde de gösterilir.
- **Olmazsa:** Çok adımlı işlerde (5+ dosya) model nerede kaldığını kaybeder, adım atlar ya da erken
  "bitti" der. **Compaction sonrası** asıl görev ve kalan adımlar özette kaybolabilir (testte ismin
  kaybolduğunu gördük) — liste ayrı tutulursa özetlenmez, her istekte aynen gider.
- **Maliyet:** ~90 token tanım + liste içeriği. Plan'da yalnız cloud için düşünülmüştü; local'de de
  değerli.

### B. `multiedit` — tek dosyada birden çok düzenleme ★★★
- **Ne:** Aynı dosyaya `[{old, new}, …]` listesi, hepsi ya uygulanır ya hiçbiri (Claude Code MultiEdit,
  Crush multiedit).
- **Olmazsa:** N değişiklik = N araç çağrısı = N kez tüm bağlamı modele göndermek. Local'de her tur
  saniyeler sürüyor; 32 turluk testte yeniden adlandırma için 15+ `edit` çağrısı gördük. Ayrıca yarıda
  kalan seri düzenleme dosyayı yarım bırakabilir.
- **Not:** opencode'un `patch` formatı (çok dosyalı) GPT'ye özel; küçük modeller patch sözdiziminde
  hata yapıyor. Tek dosyalı liste daha güvenli.

### C. `ls` — proje ağacı ★★★
- **Ne:** Klasör ağacını derinlik sınırıyla, `node_modules`/`.git`/`bin` gibi klasörleri atlayarak
  gösterir (Crush ls, Cline list_files). Plan'da cloud için vardı.
- **Olmazsa:** Model projeyi tanımak için `glob "**/*"` yapıyor (testte gördük) — büyük projede 200
  dosyalık düz liste bağlamı doldurur ve yapıyı (hangi klasörde ne var) göstermez. `read` ile klasör
  klasör gezmek çok tur alır.

### D. `symbols` — kod haritası ★★★
- **Ne:** Dosya ya da klasördeki fonksiyon, tip, sınıf imzalarını satır numaralarıyla listeler, gövdeleri
  okumadan (Cline list_code_definition_names, Aider repo map). Go için `go/ast` ile kesin; diğer diller
  için regex tabanlı (ctags benzeri).
- **Olmazsa:** "X nerede tanımlı / bu dosyada ne var" sorusu için model tüm dosyayı okur. 1.000 satırlık
  dosya ~10K token: 48K bağlamın beşte biri. Küçük bağlamla çalışmanın en büyük tasarruf kalemi.

### E. Düzenleme sonrası otomatik kontrol (diagnostics) ★★
- **Ne:** `edit`/`write` sonrası dile göre hızlı kontrol (Go: `gofmt -l` + `go vet` paketi, ya da
  derleme) ve hataları aynı araç sonucuna eklemek. Aider'ın lint döngüsü, Crush/opencode'un LSP
  tanıları. Ayrı araç değil, `edit`'in davranışı olabilir (0 ek token).
- **Olmazsa:** Model derleme hatasını ancak `bash go build` çalıştırırsa görür; bu da onay ister ve bir
  tur daha harcar. Küçük modeller kontrol etmeyi sık unutuyor.

### F. Arka planda `bash` (+ çıktı okuma / durdurma) ★★
- **Ne:** `bash` için `background: true`; dönen ID ile sonra çıktıyı okuma ve süreci durdurma
  (Claude Code BashOutput/KillShell, opencode shell background).
- **Olmazsa:** Sunucu, `go run`, watcher gibi bitmeyen komutlar 120 sn bekler ve öldürülür. "Sunucuyu
  başlat, sonra curl ile dene" yapılamaz.

### G. `webfetch` — sayfa okuma ★★
- **Ne:** Bir URL'yi indirip markdown'a çevirir, boyut sınırıyla. Plan'da cloud için vardı.
- **Olmazsa:** Model kütüphane belgesine, issue'ya, changelog'a bakamaz; eğitim verisindeki (eski)
  bilgiyle yazar. Kullanıcı URL verse bile okuyamaz.
- **Dikkat:** Dışarıya istek demek; izin sorulmalı (local'in "veri dışarı çıkmaz" vaadine dokunur).

### H. `question` — kullanıcıya seçenekli soru ★
- **Ne:** Model iş ortasında seçenekli soru sorar, cevabı alıp devam eder (opencode question, Cline,
  Claude Code AskUserQuestion).
- **Olmazsa:** Model soruyu düz metinle sorup turu bitirir; cevap yeni mesajla gelir. Çalışıyor ama iş
  ortasında akış kesilir. Bugünkü hali yeterli olabilir.

### I. `websearch` — arama ★
- **Ne:** Sorgu ile web araması (bir arama sağlayıcısı / API key gerekir).
- **Olmazsa:** URL'yi bilmediği belgeyi bulamaz. G olmadan anlamsız; G'den sonra düşünülür.

### J. `task` / alt ajan ★
- **Ne:** Geniş bir araştırmayı ayrı bağlamda yaptırıp yalnızca sonucu almak (Claude Code Task,
  opencode subagent).
- **Olmazsa:** Büyük aramalar ana bağlamı doldurur. **Ama** local'de tek GPU'da aynı model sırayla
  çalışır; kazanç bağlamda, süre artar. Cloud tarafında daha anlamlı.

### K. `delete` / `move` — dosya silme/taşıma ★
- **Ne:** Proje içinde dosya silme/taşıma, ayrı izin kategorisiyle.
- **Olmazsa:** Bugün `bash` ile (`Remove-Item`, `Move-Item`) yapılıyor; çalışıyor ama izin diyaloğunda
  ne olacağı daha az okunaklı ve klasör dışı kontrolü yok.

### L. Resim / PDF okuma ☆
- **Ne:** `read` ile görsel/PDF'i modele vermek (opencode read, Codex view_image).
- **Olmazsa:** Ekran görüntüsü, tasarım, PDF belge kullanılamaz. Görsel destekli model gerekir
  (qwen35-coder'ın yetenekleri arasında `vision` yok) — şimdilik etkisiz.

### Bilinçli olarak dışarıda bırakılanlar
- **patch (çok dosyalı unified diff):** küçük modeller sözdiziminde hata yapıyor; B daha güvenli.
- **browser, generate_image, worktree, notebook, Code Mode/execute, skill, MCP:** ilk sürüm kapsamı
  dışında (PLAN.md bölüm 1).

## 4. Özet tablo

| | Araç | Öncelik | Olmazsa model ne yapamaz | Yaklaşık maliyet |
|---|---|---|---|---|
| A | todo | ★★★ | Uzun işlerde adımları ve hedefi compaction'dan sonra kaybeder | ~90 token |
| B | multiedit | ★★★ | Çoklu değişikliği tek turda yapamaz; tur sayısı ve süre katlanır | ~100 token |
| C | ls | ★★★ | Proje yapısını ucuza göremez, glob ile bağlamı doldurur | ~50 token |
| D | symbols | ★★★ | Tanımı bulmak için tüm dosyayı okur (bağlamın büyük kısmı) | ~70 token |
| E | edit sonrası kontrol | ★★ | Derleme hatasını görmeden "bitti" der | 0 (davranış) |
| F | arka plan bash | ★★ | Sunucu/watcher başlatıp deneyemez | ~40 token (parametre) |
| G | webfetch | ★★ | Belge/URL okuyamaz | ~60 token |
| H | question | ★ | İş ortasında seçenekli soru soramaz (metinle sorabilir) | ~60 token |
| I | websearch | ★ | Bilmediği belgeyi bulamaz | ~40 token + API |
| J | task (alt ajan) | ★ | Büyük aramayı ayrı bağlamda yapamaz | ~80 token |
| K | delete/move | ★ | (bash ile yapabiliyor; izin daha kaba) | ~50 token |
| L | resim/PDF | ☆ | Görsel okuyamaz (model desteği yok) | — |

## 5. Seçim

29.11.2026 — kullanıcı **A, B, C, D, E, F**'yi seçti. Bir sonraki işte yapılacak; G–L şimdilik yok.

| | İş | Bitti sayılma ölçütü |
|---|---|---|
| A | `todo` aracı: modelin adım listesi; arayüzde gösterilir; compaction'da özetlenmez, her istekte aynen gider | Liste uzun bir işte güncelleniyor; compaction sonrası kalan adımlar modelde duruyor |
| B | `multiedit` aracı: tek dosyaya `[{old, new, all?}]` listesi, hepsi ya da hiçbiri; `edit`'in toleranslı eşleşmesini kullanır, tek diff önizlemesi | Yeniden adlandırma tek çağrıda; bir parça eşleşmezse dosya değişmiyor |
| C | `ls` aracı: derinlik sınırlı ağaç, `skipDirs` ve `.gitignore`'a uyar, dosya sayısı sınırı | Büyük projede yapıyı tek çağrıda, sınırlı token'la gösteriyor |
| D | `symbols` aracı: dosya/klasördeki fonksiyon, tip, sınıf imzaları + satır no. Go için `go/ast`, diğer diller (TS/JS, Python, C#, Java, Rust) için regex | "X nerede tanımlı" tüm dosyayı okumadan cevaplanıyor |
| E | `edit`/`write`/`multiedit` sonrası otomatik kontrol: dile göre hızlı denetim (Go: `gofmt` + derleme/`go vet`), hatalar araç sonucuna eklenir; config ile kapatılabilir | Bozuk düzenlemenin hatası aynı turda modele dönüyor |
| F | Arka planda `bash`: `background: true` → ID; çıktı okuma ve durdurma (ayrı araçlar ya da `bash` parametreleri); program kapanınca süreçler ölür | Sunucu başlatılıp ayrı bir çağrıyla denenebiliyor; sızan süreç kalmıyor |

Dikkat edilecekler:
- Yerel prompt bütçesi (≤ 2.000 token): A+B+C+D+F tanımları ~350 token ekler; ölçülecek (`TestLocalToolDescriptionsBudget`, entegrasyon testi).
- Plan modunda yalnızca okuyan araçlar: `ls`, `symbols`, `todo` (plan da liste tutabilir); `multiedit` ve arka plan `bash` yok.
- İzinler: `multiedit` = `edit` izni; arka plan `bash` = `bash` izni (salt-okur kuralı aynen); `ls`/`symbols`/`todo` onaysız.
- Değerlendirme: 10 görevlik eval ve 32 turluk oturum testi yeni araçlarla tekrar koşulacak; çok dosyalı / çok adımlı yeni görevler eklenebilir.

## 6. Durum

29.11.2026 — A–F yazıldı ve birim testleri var (27 test). Gerçek model (qwen35-coder 9B) ölçümü KARARLAR.md'de.

| | Durum | Gerçek modelle görülen |
|---|---|---|
| A `todo` | Var; compaction'da liste aynen korunuyor | Uzun 6 dosyalı görevde bile (`TestEvalTodoLongTask`, 7 koşu) model hiç çağırmadı |
| B `multiedit` | Var; ham tab'lı JSON metni onarılıyor | Yeniden adlandırmada kullanıldı; bir kez Ollama parser hatası (şüpheli, kanıtlanmadı) |
| C `ls` | Var | Model "dosyaları listele"de kendiliğinden kullandı |
| D `symbols` | Var | Model tanım ararken kendiliğinden kullandı |
| E Düzenleme sonrası kontrol | Var (`general.check_after_edit`) | `go.mod`'suz projede de `go vet` (dosya listesiyle); yarım yeniden adlandırmada "undefined" hatası modele gidiyor ve çoğu koşuda düzeltiyor |
| F Arka plan `bash` | Var (`background`/`job`/`stop`) | Birim testinde gerçek sunucu başlatıp kapatıldı; modelle denenmedi |

Bütçe: araç açıklamaları ~594/600 (test tahmini), gerçek "merhaba" isteği 1.614/2.000 token.
