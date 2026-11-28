# ocak

Terminal üzerinde çalışan, yerel (Ollama) ve bulut (OpenRouter) modellerle kullanılan bir kodlama ajanı.
Go ile yazılır, tek `.exe` olarak dağıtılır.

> Durum: planlama. Henüz kod yok.

## Neden?

opencode gibi araçlar bulut modellerine göre tasarlanmış. 8 GB ekran kartında çalışan 8B bir model
ve 16K bağlamla kullanıldığında tek kelimelik bir mesaj bile bağlamın %89'unu harcıyor.
Ayrıntılar ve ölçümler: [docs/GEREKCE.md](docs/GEREKCE.md)

## Plan

Mimari, local/cloud tarafları, `/settings` ekranı, durum çubuğu ve yol haritası:
[docs/PLAN.md](docs/PLAN.md)

## Hedef özellikler

- **Local (Ollama):** native API, istek başına `num_ctx`, yalın prompt (≤ 2.000 token),
  gerçek token sayımı, VRAM hesabı, GPU/VRAM/sıcaklık izleme
- **Cloud (OpenRouter):** model kataloğu, maliyet ve kredi takibi, oturum bütçesi, API key keyring'de
- **Terminal arayüzü:** sohbet, araç çağrıları, izin diyaloğu, `/settings`, `/model`, `/tokens`, `/doctor`
