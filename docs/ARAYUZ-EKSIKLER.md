# Arayüz eksikleri: diğer harness'larla karşılaştırma (03.12.2026)

Windows Terminal'de (140×40) gerçek `qwen35-coder` ile bir bypass turu koşuldu. Ölçüt olarak Claude Code,
opencode, Codex CLI ve aider alındı. "Gözlem" sütunu GUI'de görüleni, "Kod" sütunu ilgili yeri gösterir.

## Öncelik 1: konuşmayı okuyamamak

| # | Eksik | Gözlem / neden | Diğerlerinde |
|---|---|---|---|
| 1 | **Fare tekerleğiyle kaydırma yok** — ✅ **yapıldı 03.12.2026**: tekerlek 3 satır kaydırır, seçim Shift+sürükle | Tekerlek 10 tık yukarı: ekran hiç değişmedi. `tea.WithAltScreen()` var ama `tea.WithMouseCellMotion()` yok (`cmd/ocak/main.go:102`); viewport fare olayı almıyor. Alt screen'de terminalin kendi geçmişi de yok. Yalnız PgUp/PgDn çalışıyor ve bu `/help` dışında hiçbir yerde yazmıyor. | opencode, Claude Code: tekerlek ve PgUp/PgDn. Codex CLI: çıktıyı terminalin kendi geçmişine yazar (inline mod), terminal kaydırması çalışır. |
| 2 | **Çıkınca konuşma kayboluyor** — ✅ **yapıldı 03.12.2026**: çıkışta konuşma terminale yazılır (diske kayıt #18 ile) | Alt screen kapanınca terminalde hiçbir şey kalmıyor; konuşma diske de yazılmıyor. | Claude Code / Codex: konuşma terminal geçmişinde kalır, oturum diske kaydedilir. |
| 3 | **Kaydırılmışken "yeni içerik var" göstergesi ve "en alta dön" yok** — ✅ **yapıldı 03.12.2026**: `↑ scrolled · N lines below`, Ctrl+Home/Ctrl+End | `refresh` yukarıdayken sabit kalıyor ama hangi konumda olunduğu (ör. `↑ 40 satır`) görünmüyor. | opencode: kaydırma çubuğu / konum. |
| 4 | **Metin seçip kopyalama zor** | Fare yakalanmadığı için WT'de sürükleyerek seçim mümkün ama satırlar `Width(w)` ile sarıldığından kopyalanan metin satır sonlarıyla kırık geliyor; son cevabı kopyalama komutu yok. | aider `/copy`, opencode yanıt kopyalama, Claude Code `/copy`. |

## Öncelik 2: araç çağrıları

| # | Eksik | Gözlem / neden | Diğerlerinde |
|---|---|---|---|
| 5 | **Araç çıktısı açılamıyor** — ✅ **yapıldı 03.12.2026**: Ctrl+O hepsini açar/kapatır | Satıra tıklamak bir şey yapmıyor. Sohbette yalnız `Summary` ya da çıktının ilk satırı var (`turn.go` `showToolResult`); tam çıktı hiç saklanmıyor. | Claude Code: `Ctrl+O` ayrıntılı döküm; opencode: araç bloğu açılır/kapanır; Codex `Ctrl+T` döküm. |
| 6 | **`bash` çıktısı hiç görünmüyor** — ✅ **yapıldı 03.12.2026**: son 4 satır | Başarılı `bash` için sohbette yalnız `exit 0 · 1.2s` var (`bash.go:132`); test sonucunu kullanıcı göremiyor. | Hepsi çıktının ilk/son birkaç satırını gösterir, tamamı açılabilir. |
| 7 | **Uzun hata satırı `…` ile kesiliyor** — ✅ **yapıldı 03.12.2026**: mesajın tamamı (6 satıra kadar) | `multiedit` hatası "copy the lines to change exactly, with…" diye kesildi; tamamını görmenin yolu yok. | Açılabilir blok. |
| 8 | **Komut çalışırken canlı çıktı yok** — ✅ **yapıldı 03.12.2026**: son 5 satır ve süre | Yalnız `running…` spinner'ı; uzun testte ne olduğu belli değil, süre sayacı da yok. | Claude Code / Codex: canlı son satırlar ve geçen süre. |
| 9 | **Diff 20 satırda kesiliyor, açılamıyor** — ✅ **yapıldı 03.12.2026**: Ctrl+O ile 400 satıra kadar | `chatDiffLines = 20`, "… N more lines". | Açılabilir. |
| 10 | **Düşünme (thinking) gösterilmiyor** — ✅ **yapıldı 03.12.2026**: tek satır, Ctrl+O ile tamamı | Ajan `EventThinkingDelta` gönderiyor ama TUI'de karşılığı yok; `think = true`'da model uzun süre "thinking…" der, içerik görünmez. | Claude Code: daraltılmış düşünme bloğu, açılabilir. |

## Öncelik 3: giriş ve akış

| # | Eksik | Gözlem / neden | Diğerlerinde |
|---|---|---|---|
| 11 | **↑ ile önceki mesajı geri çağırma yok** — ✅ **yapıldı 04.12.2026**: ↑/↓ oturum içi geçmiş, taslak korunur | Girdi geçmişi tutulmuyor. | Hepsinde var; Claude Code'da `Ctrl+R` arama. |
| 12 | **Cevap sürerken mesaj sıraya alınamıyor** | "a reply is still streaming; press Esc to stop it first" (`turn.go:99`). | Claude Code / Codex: yazılan mesaj sıraya girer ya da araya alınır. |
| 13 | **`@dosya` ile dosya ekleme / tamamlama yok** | | Claude Code, opencode, aider (`/add`). |
| 14 | **`!komut` ile doğrudan kabuk yok** | | Claude Code `!`, opencode `!`, aider `/run`. |
| 15 | **Harici editörde yazma yok** | Uzun prompt için 3 satırlık kutu dar. | Claude Code / opencode `Ctrl+G` / `Ctrl+X E`. |
| 16 | **Geri alma / checkpoint yok** | Ajanın yaptığı değişikliği tek tuşla geri almak yok. | Claude Code `Esc Esc` rewind, opencode `/undo` `/redo`, aider `/undo` (git). |
| 17 | **Elle `/compact` yok** | Yalnız eşikte otomatik. | Claude Code, opencode. |

## Öncelik 4: oturum ve proje

| # | Eksik | Diğerlerinde |
|---|---|---|
| 18 | Oturuma devam (`/resume`, `--continue`) — PLAN'da zaten var | Hepsi |
| 19 | Konuşmayı dışa aktarma (`/export` Markdown) | Claude Code, opencode `/share` |
| 20 | Proje talimat dosyası (`AGENTS.md` / `OCAK.md`) okunmuyor | Claude Code (CLAUDE.md), opencode/Codex (AGENTS.md) |
| 21 | Asistan metninde Markdown render yok (kod blokları, başlıklar düz metin) | opencode/Claude Code (glamour benzeri) |
| 22 | Tur sonu bilgisi yok: süre, token, (bulutta) maliyet satırı | Claude Code / Codex |
| 23 | Uzun tur bitince bildirim (terminal zili / toast) yok | Claude Code, Codex |

## Kod taramasında bulunanlar (09.12.2026, doğrulanacak)

Arayüz dışı; kod okunarak bulundu, gerçek kullanımda henüz denenmedi. Her biri ele alınmadan önce doğrulanacak,
aralarından seçilerek düzeltilecek. Acil değil.

| # | Eksik | Kod / neden | Öneri |
|---|---|---|---|
| 24 | **`bash` için "always" tüm komutları açıyor** (güvenlik) — ✅ **doğrulandı ve düzeltildi 10.12.2026**: izin programa bağlı (bkz. GUVENLIK-DOGRULAMA.md) | `GrantKey` bash için yalnız `"bash"` döndürüyor (`permission.go:127`). Bir kez `go test`'e "always" demek, oturumun geri kalanında `Remove-Item -Recurse` gibi komutları da onaysız çalıştırıyor. | Komut önekine göre izin (Claude Code: `go test:*`). |
| 25 | **Çalışma dizini sınırı symlink/junction ile aşılabilir** (güvenlik) — ✅ **doğrulandı ve düzeltildi 10.12.2026**: gerçek yol karşılaştırılıyor, hard link de kapsandı | `Inside()` yolu yalnız metin olarak karşılaştırıyor, `EvalSymlinks` yok (`tools.go:119`). Proje içinde dışarıyı gösteren bir junction varsa oradan dışarı yazılabilir. | Karşılaştırmadan önce yolu çözmek (var olmayan dosyada en yakın var olan üst klasörü). |
| 26 | **Ağ isteklerinde zaman aşımı yok** | İki sağlayıcı da `&http.Client{}`; akışın durduğunu fark eden kontrol yok. Ollama takılırsa (CPU'ya taşma, yüklenirken asılı kalma) tur Esc'e kadar bekler. OpenRouter'da 3 deneme var, Ollama'da yok. | Akışta boşta kalma süresi (ör. N sn hiç veri yoksa uyarı/iptal); Ollama'ya da deneme. |
| 27 | **Arka plan işleri arayüzde görünmüyor** | `RunningJobs()` var ama TUI çağırmıyor. Kullanıcı modelin başlattığı dev sunucusunu göremiyor, durduramıyor; işler yalnız çıkışta öldürülüyor. | Durum çubuğunda `⚙ 1 job`, `/jobs` komutu (listele, durdur). |
| 28 | **Log dosyası yok** | Kodda hiç log yazılmıyor; kullanıcının gördüğü hata sonradan incelenemiyor. Açık konu "Ollama qwen3.5 parser hatasının sıklığı" gerçek kullanımdan ölçülemiyor. | `%LOCALAPPDATA%\ocak\logs` altında ham istek/yanıt kaydı (key yazılmadan). |
| 29 | **Ollama kapalı / model kurulu değilse durum belirsiz** | Açılışta sağlık kontrolü yok gibi: `Version()` yalnız `/settings`'te. Model yoksa yalnız "run `ollama pull`" deniyor; arayüzden indirme yok (`/api/pull`). | `/doctor` ile birlikte: açılışta kontrol, seçiciden indirme. |

## Turda görülen küçük hatalar

- ✅ (04.12.2026) `stopped: the model repeated the same call 3 times` notu, ait olduğu `read calc.py` satırından **önce** çıkıyor
  (sıralama ters).
- ✅ (04.12.2026, yalnız en yeni liste tam gösterilir) `todo` iki kez gösteriliyor (her güncellemede tam liste); uzun turlarda ekranın çoğunu kaplıyor.
  Claude Code tek, yerinde güncellenen bir liste gösterir.

## Durum

03.12.2026: 1, 2, 3, 5, 6, 7, 8, 9, 10 yapıldı (ayrıntı ve gerekçe: KARARLAR.md aynı tarih). Sırada 4 ve 11–23.
04.12.2026: 11 ve iki küçük hata yapıldı. Sırada 4, 12–23.
09.12.2026: Kod taramasından 24–29 eklendi (doğrulanacak). Model seçicide Ctrl+F'nin filtreyi bozması düzeltildi
(Windows'ta tek başına Ctrl `\x00` gönderiyordu; kontrol karakterleri artık atılıyor).
Yapılanlar Windows Terminal'de gerçek `qwen35-coder` ile denendi: tekerlek, ipucu satırı, canlı `bash` çıktısı,
Ctrl+O açık görünüm ve çıkışta terminalde kalan konuşma.
10.12.2026: 24 ve 25 PoC ile doğrulandı ve düzeltildi (docs/GUVENLIK-DOGRULAMA.md). Sırada 26–29.
