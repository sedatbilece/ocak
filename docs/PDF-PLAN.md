# PDF oluşturma — plan

> Tarih: 30.11.2026 · Durum: **uygulandı (30.11.2026)** — araç varsayılan listelerde yok, `/set local.tools …,pdf`
> ile açılır. Ölçüm ve sapmalar KARARLAR.md'de (qwen3.5-9b, 9/9).

## 1. Amaç

Model belgeyi Markdown ya da HTML olarak yazar, ocak bunu PDF'e çevirir. Model PDF'in iç yapısıyla hiç
uğraşmaz. İş tamamen çevrimdışı olmalı (hedef: dış modelsiz kodlama + temel bilgisayar işleri).

Kapsam dışı (sonraki işler): var olan PDF'i okuma/düzenleme, birleştirme/bölme, form doldurma.

## 2. Ön deneme (30.11.2026, bu PC)

```powershell
msedge.exe --headless=new --disable-gpu --no-pdf-header-footer --user-data-dir=<geçici> --print-to-pdf=out.pdf file:///.../in.html
```

- Edge `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe` yolunda; Windows 10/11'de hazır gelir.
- Küçük bir sayfa **2,3 sn**, 154 KB. Türkçe karakterler ve emoji doğru, metin seçilebilir (aranabilir PDF),
  üst/alt bilgi yok.
- Edge stderr'e zararsız bir hata yazıyor (`LoadEnclaveImageW failed`); çıktı bu satıra göre değil, dosyanın
  oluşup oluşmadığına göre değerlendirilmeli.

## 3. Yaklaşım

| Seçenek | Artı | Eksi | Karar |
|---|---|---|---|
| **Edge/Chrome headless** | Tam HTML/CSS (tablo, font, sayfa sonu, `@page`), Windows'ta kurulum yok, tek `.exe` büyümez | Tarayıcıya bağlı; Linux/macOS'ta Chrome/Chromium gerekir; her çağrı ~2 sn | **Seçildi** |
| Saf Go PDF kütüphanesi (gofpdf vb.) | Bağımlılıksız, hızlı | HTML/CSS yok; tablo, Türkçe font, düzen elle; model çıktısı zayıf görünür | Hayır |
| wkhtmltopdf, pandoc, LaTeX | Kaliteli | Ayrı kurulum; tek `.exe` hedefine aykırı | Hayır |

Markdown → HTML için saf Go `github.com/yuin/goldmark` (+ GFM tabloları) eklenir. Tek yeni bağımlılık bu.

## 4. Araç: `pdf`

```json
{"source": "report.md", "output": "report.pdf"}
```

- `source`: çalışma dizinindeki `.md` ya da `.html` dosyası. Model önce bunu `write` ile oluşturur — böylece
  kaynak dosyada kalır, sonradan `edit` ile düzeltilip yeniden üretilebilir (PDF'i düzenlemek yerine).
- `output`: isteğe bağlı; yoksa kaynakla aynı ad, `.pdf` uzantısı.
- Akış:
  1. `.md` ise goldmark ile HTML'e çevrilir ve gömülü bir şablona konur (`go:embed`, sade CSS: Segoe UI /
     sistem fontu, A4, kenar boşlukları, tablo çizgileri, kod blokları, `h1` öncesi sayfa sonu yok).
     `.html` ise olduğu gibi kullanılır.
  2. HTML geçici dosyaya yazılır (göreli resim yolları için kaynakla aynı klasörde, gizli adla; iş bitince silinir).
  3. Tarayıcı bulunur: `general.pdf_browser` ayarı → Edge'in bilinen yolları → Chrome → `PATH`'te
     `msedge`/`chrome`/`chromium`. Bulunamazsa açık hata: "No Edge or Chrome found; set general.pdf_browser".
  4. Headless yazdırma, 60 sn zaman aşımı, geçici `--user-data-dir` (kullanıcının Edge profiline dokunmaz).
  5. Sonuç: `report.pdf created (3 pages, 48 KB)`. Sayfa sayısı PDF'teki `/Type /Page` sayımıyla.
- **İzin:** dosya yazdığı için `write` gibi onay ister; çalışma dizini dışına yazamaz; var olan PDF'in
  üzerine yazacaksa izin penceresinde belirtilir. Plan modunda yok.
- **Çevrimdışılık / güvenlik:** HTML'deki dış kaynaklar (CDN fontu, uzak resim) ağa çıkmasın diye
  tarayıcıya ağ kapatma bayrağı verilir (aday: `--host-resolver-rules="MAP * ~NOTFOUND , EXCLUDE localhost"`)
  ve JavaScript kapatılır (aday: `--blink-settings=scriptEnabled=false`). İkisi de denenip doğrulanacak.

## 5. Token bütçesi

Yerel araç açıklamaları ~594/600. `pdf` aracı tahminen ~45 token. Seçenekler:

1. **Başta varsayılan listede değil** (önerilen): araç kodda var, `local.tools`/`cloud.tools`'a eklenerek
   açılır. Bütçe testi değişmez. Eval sonucuna göre karar verilir.
2. Varsayılana almak istenirse önce mevcut açıklamalardan ~45 token yer açılır (CLAUDE.md kuralı).
3. İleride "belge" modu/profili (computer use ile birlikte düşünülen ayrı araç listesi) açılırsa `pdf` oraya girer.

Prompt'a yeni kural eklenmez; ölçülmüş bir hata çıkarsa düşünülür (PROMPT-ANALIZ.md kuralı).

## 6. Adımlar

| No | İş | Bitti ölçütü |
|---|---|---|
| 1 | Tarayıcı bulma + headless çağrı (`internal/tools/pdf.go`, `pdf_browser_*.go`) | Birim testi: sahte tarayıcı yoluyla argümanlar doğru; gerçek Edge testi `OCAK_PDF_REAL=1` ile |
| 2 | Markdown → HTML (goldmark) + gömülü şablon | Başlık, liste, tablo, kod bloğu, Türkçe karakter içeren örnek doğru PDF'e dönüşüyor |
| 3 | `pdf` aracı: argümanlar, izin, yol kontrolü, sonuç satırı, hata mesajları | `tools_test` ve izin testleri; dizin dışı/bilinmeyen uzantı öğretici hata veriyor |
| 4 | Ağ ve JS kapatma bayraklarının doğrulanması | Uzak `<img>` içeren HTML'de ağ isteği yok, PDF yine oluşuyor |
| 5 | Config: `general.pdf_browser` (+ `Fields` girdisi, `/settings`) | Config ↔ alan tablosu testi geçiyor |
| 6 | Eval görevleri: "bu CSV'den tablo içeren rapor PDF'i oluştur", "README'yi PDF'e çevir", "ilk PDF'teki başlığı düzelt ve yeniden üret" | Zayıf modelle (`qwen/qwen3.5-9b`, yerel profil) 3 tekrar; PDF var, metni beklenen içeriği taşıyor |
| 7 | Kayıt: KARARLAR satırı, README "Durum", PLAN yol haritası | — |

Tahmini süre: 1–2 gün. Eval'de PDF içeriğini kontrol etmek için metin çıkarma gerekir; testte Edge'in
yazdığı PDF'in metni ya basit bir Go ayrıştırıcıyla ya da kaynak HTML'in kontrolüyle doğrulanır (karar adım 6'da).

## 7. Açık sorular

- Linux/macOS'ta Chrome yoksa ne olacak? Şimdilik açık hata; ileride saf Go yedek düşünülebilir.
- Şablonda kullanıcıya özel CSS (`.ocak/pdf.css` gibi) istenir mi?
- `pdf` varsayılan yerel listeye girecek mi (bütçe), yoksa ayrı belge modunu mu bekleyecek?
