# Open LLM Router – Roadmap

## v0.2 – Úklid a osamostatnění

- [x] Odstranit nepoužívanou logiku původního vzdáleného katalogu.
- [x] Prověřit a odstranit zbývající prémiové funkce a paywall.
- [x] Zachovat autentizaci, šifrování a bezpečnostní mechanismy.
- [x] Odstranit neaktuální názvy, odkazy a dokumentaci upstreamu.
- [x] Zjednodušit konfiguraci a proměnné prostředí.
- [x] Provést [audit npm závislostí](docs/npm-audit.md).
- [x] Vyřešit nálezy auditu v hlavním projektu i v desktopové aplikaci.
- [x] Rozdělit příliš rozsáhlé moduly na menší komponenty.
- [x] Ověřit kompatibilitu existujících databázových migrací.

## v0.3 – Dynamic Model Catalog

- [x] Automaticky získávat katalogy přímo z API providerů.
- [x] Zapnout automatickou discovery jako součást jednoduchého nastavení.
- [x] Zavést jednotné schéma modelů a providerů.
- [x] Nahradit pevná pravidla pružnými provider-specific pravidly.
- [x] Rozlišovat verified free, freemium, trial, paid a unknown.
- [x] Synchronizovat nové, změněné a vyřazené modely.
- [x] Uchovávat čas poslední synchronizace a důvod zamítnutí modelu.
- [x] Rozlišovat model od konkrétního poskytovatele a endpointu.
- [x] Přidat podporu vlastního filtrování modelů.
- [x] Přidat bezpečnou správu velkých a stránkovaných katalogů.

[Dokumentace katalogu](docs/en/architecture/05-catalog-sync.md) · Přehled zahrnuje i poskytovatele bez API pro výpis modelů. U nich zobrazuje lokálně známé položky.

## v0.4 – Provider Management

- [x] Standardizovat rozhraní provider adaptérů.
- [x] Umožnit přidávání OpenAI-compatible providerů bez změny zdrojového kódu.
- [x] Přidat test připojení a ověření API klíče.
- [x] Přidat správu více autorizovaných klíčů a účtů v mezích pravidel providerů.
- [x] Automaticky detekovat capabilities a kontextové okno.
- [x] Přidat stav poskytovatele a poslední chybu.
- [x] Vytvořit dokumentaci pro komunitní adaptéry.

[Dokumentace adaptérů](docs/en/architecture/07-provider-adapters.md)

## v0.5 – Smart Routing Engine 2.0

- [ ] Refaktorovat existující router a fallback engine.
- [x] Přidat striktní režim free-only bez přechodu na placený model.
- [ ] Zohledňovat tools, vision, reasoning a kontextové okno.
- [ ] Vylepšit modelové skupiny a automatické rozpoznávání checkpointů.
- [ ] Zohledňovat skutečné sdílené kvóty poskytovatelů.
- [x] Vylepšit circuit breaker a Retry-After.
- [x] Rozlišovat chyby modelu, API klíče a poskytovatele.
- [x] Přidat celkový časový rozpočet požadavku.
- [x] Zabránit nebezpečnému opakování požadavků po zahájení streamu.
- [x] Vysvětlovat, proč router vybral konkrétní model.

## v0.6 – Analytics & Quota Intelligence

- [ ] Rozlišovat TTFB a skutečný TTFT.
- [ ] Zobrazovat rychlost generování v tokenech za sekundu.
- [ ] Přidat p50 a p95 latence a úspěšnost.
- [ ] Zobrazovat kompletní průběh fallbacku.
- [ ] Oddělit skutečné a odhadované čerpání kvóty.
- [ ] Předpovídat vyčerpání denního limitu.
- [ ] Přidat porovnání modelů a providerů.
- [ ] Přidat benchmark s nastavitelným rozpočtem kvóty.
- [ ] Zavést nastavitelné uchovávání logů a export statistik.

## v0.7 – Nové uživatelské rozhraní

- [ ] Vytvořit jednoduchý onboarding.
- [ ] Předělat hlavní dashboard.
- [ ] Zpřehlednit seznam providerů a API klíčů.
- [ ] Přidat pokročilé filtrování modelů.
- [ ] Zjednodušit nastavení fallback řetězců.
- [ ] Přidat API Playground.
- [ ] Přidat sekci pro připojení externích AI klientů.
- [ ] Skrýt pokročilé funkce do samostatného režimu.

## v0.8 – Kompatibilita s AI agenty

- [ ] Ověřit kompatibilitu OpenAI Chat Completions.
- [ ] Ověřit OpenAI Responses API pro Codex.
- [ ] Ověřit Anthropic Messages API.
- [ ] Ověřit streaming, tool calls a strukturované výstupy.
- [ ] Přidat profily pro Codex, OpenClaw a Hermes.
- [ ] Podporovat dlouhé agentní relace a velká kontextová okna.
- [ ] Přidat integrační příklady pro Python, JavaScript a C#.

## v0.9 – Nasazení a stabilita

- [ ] Připravit odlehčený produkční Docker image.
- [ ] Přidat publikování image do GitHub Container Registry.
- [ ] Prověřit provoz na Debianu s 8 GB RAM.
- [ ] Zavést automatické zálohy databáze.
- [ ] Otestovat souběžné požadavky a dlouhé streamy.
- [ ] Otestovat aktualizace bez ztráty nastavení.
- [ ] Zabezpečit vzdálený přístup, logy a vlastní endpointy.
- [ ] Zavést CI pro build, lint a regresní testy.

## v1.0 – Veřejná open-source verze

- [ ] Dokončit README a instalační dokumentaci.
- [ ] Zachovat původní licenční a copyrightové informace.
- [ ] Připravit CONTRIBUTING a pravidla pro komunitní adaptéry.
- [ ] Vytvořit GitHub release a changelog.
- [ ] Přidat screenshoty a ukázky použití.
- [ ] Zdokumentovat známá omezení a zavést systém hlášení chyb.
- [ ] Publikovat první stabilní open-source verzi.
