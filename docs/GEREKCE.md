# Yerel Modeller İçin Custom Harness: Gerekçe ve Altyapı

> Tarih: 28.11.2026
> Ortam: Windows 11, RTX 4060 Ti (8 GB VRAM), Ollama 0.20.6, opencode 1.4.6
> Model: `huihui_ai/qwen3-abliterated:8b` (Q4_K_M, 5.0 GB, tools + thinking destekli, max 40K bağlam)

---

## 1. Özet

opencode bulut modelleri (200K+ bağlam) için tasarlanmış bir kodlama ajanı. Aynı altyapı 8 GB VRAM'e sığan,
8B parametreli ve 16K bağlamlı yerel bir modelde çalıştırıldığında:

- **"merhaba" yazmak bile 16.384 tokenlık bağlamın 14.524'ünü (%89) harcıyor.**
- Model listesi, bağlam boyutu ve doluluk göstergesi elle yapılandırılmadan çalışmıyor.
- Ollama'nın asıl önemli ayarları (bağlam, KV önbellek, flash attention) opencode'dan kontrol edilemiyor.

Bu belge yaşanan sorunları ölçümleriyle birlikte listeliyor ve yerel modele özel küçük bir harness'in
neden gerektiğini, nasıl kurulacağını ve hangi dille yazılabileceğini anlatıyor.

---

## 2. Yaşanan Sorunlar

### 2.1. Yüklü model opencode'da görünmüyordu

- opencode Ollama'daki modelleri **otomatik keşfetmiyor**. Yalnızca `~/.config/opencode/opencode.json`
  içine elle yazılan modelleri listeliyor.
- Config'te `qwen2.5:7b` ve `qwen3.5:9b` yazılıydı ama ikisi de yüklü değildi. Yüklü olan model ise config'te yoktu.
- **Çözüm (geçici):** model config'e elle eklendi. Her yeni `ollama pull` sonrası bu tekrar gerekiyor.

### 2.2. Bağlam doluluğu gösterilmiyordu

- opencode, modelin bağlam boyutunu Ollama'dan sormuyor. Config'te `limit.context` yoksa yüzde göstergesi çıkmıyor.
- **Çözüm (geçici):** `"limit": { "context": 16384, "output": 4096 }` elle yazıldı. Ollama tarafında bağlam
  değişirse bu sayı da elle güncellenmeli, yoksa gösterge yanlış bilgi verir.

### 2.3. Ollama bağlamı sessizce 8192'de kalıyordu

- `OLLAMA_CONTEXT_LENGTH=16384` ortam değişkeni ayarlandığı halde sunucu 8192 ile çalıştı.
- Sebep: Ollama masaüstü uygulamasının kendi ayarı (`db.sqlite → settings.context_length = 8192`)
  ortam değişkeninin üstüne yazıyor.
- opencode, OpenAI uyumlu `/v1` uç noktasını kullandığı için istek başına `num_ctx` **gönderemiyor**.
  Bağlamın kaç olduğu tamamen sunucu ayarına kalıyor ve opencode bunu bilmiyor.
- Bağlam aşıldığında Ollama hata vermiyor, **prompt'un başını sessizce kırpıyor**. Model, system prompt'un
  veya araç tanımlarının bir kısmını hiç görmeden cevap veriyor.

### 2.4. System prompt ve araçlar bağlamı daha ilk mesajda dolduruyor

Boş bir klasörde tek kelimelik "merhaba" mesajı, opencode ile Ollama arasına konan bir proxy ile yakalandı.
Token sayıları Ollama'nın kendi sayacından (`prompt_tokens`) alındı:

| Kalem | Token | Not |
|---|---:|---|
| Skill listesi (system prompt içinde) | 2.365 | Claude masaüstü uygulamasının `~/.claude/skills` klasörü |
| `skill` aracı açıklaması | 3.024 | Aynı skill listesi **ikinci kez** |
| `bash` aracı | 2.298 | Uzun kullanım talimatları |
| opencode'un temel system promptu | ~2.000 | Bulut modelleri için yazılmış, çok örnekli |
| `todowrite` aracı | 1.936 | |
| `task` (alt ajan) aracı | 1.118 | 8B model için pratikte kullanışsız |
| `edit`, `read`, `grep`, `webfetch`, `glob`, `write` | ~1.670 | |
| **Toplam** | **14.524** | 16.384'ün %89'u |

Buna opencode'un ayırdığı 4.096 tokenlık çıktı payı eklenince toplam **18.620 token** ediyor. Bu
16K'yı aşıyor, yani opencode daha ilk mesajda bağlamı "dolu" görüyor.

**Yalın ayarla test** (`skill`, `todowrite`, `task`, `webfetch` kapalı): aynı mesaj **5.792 token** tuttu.
Bu %60'lık bir azalma, ama hâlâ:

- opencode'un ~2K'lık genel promptu ve `bash` aracının 2.3K'lık açıklaması duruyor. Bunlar config'ten
  kısaltılamıyor.
- Araç açıklamaları büyük modellerin anlayacağı uzunlukta. Küçük modelde talimat fazlalığı, aracı yanlış
  çağırma ihtimalini artırıyor.

### 2.5. Diğer uyumsuzluklar

| Sorun | Etki |
|---|---|
| Qwen3'ün "thinking" çıktısı geçmişte tutulursa | Bağlam hızla dolar. Geçmişten düşürülmeli. |
| Araç çıktıları (uzun `bash`/`read` sonuçları) kırpılmıyor | Tek bir `read` 16K'yı doldurabilir |
| Sıkıştırma (compaction) eşiği büyük bağlama göre ayarlı | Küçük bağlamda ya çok geç ya sürekli tetiklenir |
| VRAM bilgisi yok | Bağlam büyütülünce model kısmen CPU'ya düşer, 5-10 kat yavaşlar, kullanıcı fark etmez |
| Model başına ayar profili yok | Sıcaklık, `num_ctx`, thinking açık/kapalı gibi ayarlar modele göre değiştirilemiyor |

---

## 3. Neden Custom Harness?

opencode'u config ile yamalamak sorunları hafifletiyor ama kökten çözmüyor, çünkü:

1. **Yanlış API katmanı:** OpenAI uyumlu `/v1` uç noktası `num_ctx`, `keep_alive`, `think` gibi
   Ollama'ya özel ayarları taşımıyor. Yerel model kontrolünün yarısı bu yüzden kaybediliyor.
2. **Varsayımlar bulut odaklı:** 200K bağlam, güçlü tool-calling ve uzun talimatları kaldırabilen
   modeller varsayılıyor. 8B/16K dünyasında her token önemli.
3. **Gözlemlenebilirlik yok:** Gerçekte kaç token gittiği, nerede kırpıldığı, modelin GPU'da mı CPU'da mı
   olduğu görünmüyor.
4. **Fork maliyeti yüksek:** opencode büyük bir TypeScript/Bun monoreposu. Her güncellemede
   fork'u ana repoyla birleştirmek sürekli bakım demek.

Yerel modele özel, küçük (birkaç bin satır) bir harness ise:

- Prompt + araç yükünü **~1.500-2.500 tokena** indirebilir (16K'nın %10-15'i).
- Gerçek bağlamı, VRAM'i ve token kullanımını anlık gösterebilir.
- Bağlam ve önbellek ayarlarını model yüklenirken, istek başına yönetebilir.

---

## 4. Harness Altyapısı

### 4.1. Genel mimari

```
┌──────────────────────────── Harness ────────────────────────────┐
│                                                                 │
│  Arayüz (TUI / CLI)                                             │
│   ├─ sohbet görünümü + stream                                   │
│   └─ durum çubuğu: model · ctx 6.1K/16K (%38) · VRAM 6.9/8 GB · │
│                    GPU %100 · tok/s                             │
│                                                                 │
│  Ajan döngüsü                                                   │
│   mesaj → model → araç çağrısı? → aracı çalıştır → sonuç → model│
│                                                                 │
│  Bağlam yöneticisi        Model yöneticisi        Araçlar       │
│   ├─ token bütçesi         ├─ /api/tags (keşif)    ├─ read      │
│   ├─ çıktı kırpma          ├─ /api/show (yetenek)  ├─ write     │
│   ├─ thinking temizleme    ├─ /api/ps (yük/VRAM)   ├─ edit      │
│   └─ özetleme (compact)    └─ profil + VRAM hesabı ├─ bash      │
│                                                    └─ grep/glob │
└──────────────────────────────┬──────────────────────────────────┘
                               │  native API: POST /api/chat
                               ▼  (options.num_ctx, think, keep_alive)
                        Ollama sunucusu → GPU
```

### 4.2. Bileşenler ve ne yapmaları gerektiği

#### a) Model yöneticisi

- **Keşif:** `GET /api/tags` ile yüklü modelleri listele. Elle config gerekmesin.
- **Yetenek:** `POST /api/show` ile `context length`, `capabilities` (tools, thinking, vision)
  ve mimari bilgisini (katman sayısı, KV head, head dim) oku.
- **VRAM'e göre bağlam önerisi:** KV önbellek boyutunu hesapla, karta sığan en büyük `num_ctx`'i öner:

  ```
  KV (bayt) = 2 × katman × kv_head × head_dim × bağlam × eleman_boyutu
  qwen3-8b: 2 × 36 × 8 × 128 = 73.728 eleman/token
    f16  → ~144 KB/token → 16K = 2.3 GB
    q8_0 → ~ 77 KB/token → 16K = 1.2 GB   (Ollama logunda ölçülen: 1.2 GiB ✓)
  ```

- **Yükleme denetimi:** model yüklendikten sonra `GET /api/ps` ile `size_vram` ve `size`'ı karşılaştır.
  Model tamamen GPU'da değilse uyar.
- **Profil dosyası** (model başına, örnek YAML):

  ```yaml
  huihui_ai/qwen3-abliterated:8b:
    num_ctx: 16384
    num_predict: 2048
    temperature: 0.6
    think: false          # kod düzenlemede kapalı, planlamada açılabilir
    keep_alive: 30m
    tools: [read, write, edit, bash, grep, glob]
  ```

> Not: `OLLAMA_FLASH_ATTENTION` ve `OLLAMA_KV_CACHE_TYPE` sunucu düzeyinde ayarlar. Harness bunları
> okuyup gösterebilir, değişiklik için Ollama'yı yeniden başlatmayı önerebilir. `num_ctx` ise
> istek başına gönderilir ve Ollama uygulamasının ayarını da ezer.

#### b) Bağlam yöneticisi

- **Token bütçesi:** `/api/chat` yanıtındaki `prompt_eval_count` ve `eval_count` gerçek sayılardır.
  Göstergeyi tahminle değil bunlarla güncelle.
- **Bütçe planı (16K örneği):**

  | Bölüm | Token |
  |---|---:|
  | System prompt | ~600 |
  | Araç tanımları (6 araç, kısa) | ~1.000 |
  | Çıktı payı | 2.048 |
  | Güvenlik payı | ~700 |
  | **Sohbet + dosyalar için kalan** | **~12.000** |

- **Araç çıktısı kırpma:** her araç sonucu için üst sınır (ör. 2.000 token). Fazlası
  "… (kırpıldı, satır 120-400 için read'i offset ile çağır)" notuyla kesilmeli.
- **Thinking temizleme:** önceki turların `thinking` içerikleri geçmişe geri gönderilmemeli.
- **Sıkıştırma:** kullanım %75'i geçince eski turları modelin kendisine kısa bir özete dönüştürt,
  son N turu olduğu gibi tut.
- **Kırpılma tespiti:** gönderilen tahmini token ile `prompt_eval_count` farkı büyükse Ollama
  kırpmış demektir. Kullanıcıyı uyar.

#### c) Araçlar

- **Minimum set:** `read` (satır aralığıyla), `write`, `edit` (eski → yeni metin değiştirme),
  `bash` (onaylı), `grep`, `glob`.
- **Açıklamalar kısa olmalı:** araç başına 1-3 cümle ve parametre şeması. Örnekler system prompt'a değil,
  gerekirse hata mesajlarına konmalı.
- **Hata mesajları öğretici olmalı:** küçük modeller yanlış parametreyle çağırır. Dönen hata,
  doğru kullanımı tek satırda göstermeli.
- **Yedek ayrıştırıcı:** native tool-calling başarısız olursa metin içindeki JSON veya `<tool_call>`
  bloklarını yakalayan bir yedek parser.
- **Güvenlik:** `bash` ve `write` için onay. Çalışma klasörü dışına yazmayı engelle.

#### d) Arayüz

- Stream edilen cevap, ayrı renkte (katlanabilir) thinking bölümü.
- Kalıcı durum çubuğu: model, bağlam doluluğu, VRAM, GPU/CPU oranı, tok/s.
- Komutlar: `/model`, `/ctx 24k`, `/think on|off`, `/compact`, `/clear`, `/tokens` (kalem kalem döküm).
- Oturum kaydı (JSON), sonradan devam etme.

### 4.3. Kullanılacak Ollama API uçları

| Uç | Amaç |
|---|---|
| `GET /api/tags` | Yüklü modeller |
| `POST /api/show` | Bağlam uzunluğu, yetenekler, mimari |
| `POST /api/chat` | Sohbet + araç çağrısı (`tools`, `options.num_ctx`, `think`, `keep_alive`, `stream`) |
| `GET /api/ps` | Yüklü model, `size_vram`, `context_length`, bitiş süresi |
| `POST /api/generate` (`keep_alive: 0`) | Modeli bellekten boşaltma |
| `nvidia-smi --query-gpu=...` | Toplam/kullanılan VRAM (Ollama dışı) |

---

## 5. Dil Seçenekleri

| Dil | Avantajlar | Dezavantajlar | Uygun olduğu durum |
|---|---|---|---|
| **Python** | En hızlı prototip. Resmi `ollama` kütüphanesi var. TUI için `textual`/`rich` çok olgun. Token/prompt deneyleri kolay. | Dağıtım için Python kurulumu gerekir. Başlangıç süresi biraz yavaş. | Kişisel kullanım, hızlı deneme, prompt/araç ayarı üzerinde çok iterasyon |
| **TypeScript (Node/Bun)** | opencode ile aynı dil, araç ve TUI kodu referans alınabilir. Resmi `ollama-js` kütüphanesi var. `ink` ile React tarzı TUI. | Node/Bun runtime gerekir. Bellek kullanımı daha yüksek. | opencode'dan parça taşımak veya ileride fork'a dönmek istenirse |
| **Go** | Ollama'nın kendisi Go ile yazılı, API tipleri birebir kullanılabilir. Tek `.exe` dağıtım, hızlı açılış. `bubbletea` ile çok iyi TUI. | Prototipleme Python'dan yavaş. | Başkalarıyla paylaşılacak, kurulumsuz çalışacak sağlam bir araç |
| **Rust** | En düşük kaynak kullanımı, tek binary. `ratatui` ile güçlü TUI. | Geliştirme süresi en uzun dil. Ajan döngüsü gibi sık değişen kodda yavaşlatır. | Uzun vadeli, performansın kritik olduğu ürün |
| **C# (.NET)** | Windows'ta doğal. Tek dosya publish. `Spectre.Console` ile iyi TUI. `OllamaSharp` kütüphanesi var. | TUI ekosistemi Go/Python kadar zengin değil. | Ekip .NET biliyorsa veya Windows masaüstü (WPF/WinUI) arayüzü isteniyorsa |

### Öneri

1. **Prototip: Python + `ollama` + `textual`.** Bu aşamada asıl iş, prompt'u ve araç açıklamalarını
   küçültüp modelin araçları doğru kullanıp kullanmadığını ölçmek. Python bu iterasyon için en hızlısı.
2. **Kalıcı sürüm: Go + `bubbletea`.** Tasarım oturunca tek `.exe` olarak yeniden yazmak kolay olur.
   Ollama'nın kendi tipleri ve VRAM hesaplama mantığı doğrudan referans alınabilir.

opencode'u forklamak ancak onun eklenti, LSP ve oturum paylaşımı gibi büyük özellikleri gerekiyorsa
mantıklı. Mevcut ihtiyaçlar (bağlam kontrolü, yalın prompt, VRAM farkındalığı) için küçük bir harness
daha az iş ve daha az bakım demek.

---

## 6. Yol Haritası

| Aşama | İçerik | Başarı ölçütü |
|---|---|---|
| **1. Çekirdek** | `/api/chat` ile stream, model keşfi, `num_ctx` gönderimi, durum çubuğu | "merhaba" ≤ 2.500 token, gösterge `prompt_eval_count` ile birebir |
| **2. Araçlar** | read/write/edit/bash/grep/glob, onay mekanizması, çıktı kırpma | 8B model basit bir dosya düzenlemesini ≥ %80 başarıyla yapıyor |
| **3. Bağlam** | thinking temizleme, otomatik özetleme, kırpılma tespiti | 30+ turluk oturum bağlamı aşmadan sürüyor |
| **4. Model yönetimi** | profiller, VRAM'e göre bağlam önerisi, GPU/CPU uyarısı | Yeni model `pull` edilince ayarsız çalışıyor |
| **5. Ölçüm** | Aynı görev setini farklı modellerde/ayarlarda koşan küçük bir benchmark | Model ve ayar seçimi ölçüme dayanıyor |

---

## Ek: Şu anki geçici ayarlar

- **Ortam değişkenleri (kullanıcı):** `OLLAMA_CONTEXT_LENGTH=16384`, `OLLAMA_FLASH_ATTENTION=1`, `OLLAMA_KV_CACHE_TYPE=q8_0`
- **Ollama uygulaması:** Settings → Context length = 16384 (yedek: `%LOCALAPPDATA%\Ollama\db-backup-before-ctx`)
- **opencode:** `~/.config/opencode/opencode.json` içinde model + `limit.context: 16384` (yedek: `opencode.json.bak`)
- **Ölçülen yük:** 16K bağlamda model 6.5 GB, %100 GPU, toplam VRAM kullanımı 6.9 / 8 GB
