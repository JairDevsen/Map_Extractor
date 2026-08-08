# 🚀 High-Throughput B2B Lead Extractor (Go + Playwright)

Um motor de alta performance em **Golang** e **Playwright** desenvolvido para raspagem, filtragem e validação em massa de dados B2B do Google Maps e Instagram.

## 🛠️ Tecnologias Utilizadas
* **Language:** Go (Golang)
* **Automation Framework:** Playwright for Go
* **Target OS:** Linux (Fedora/Wayland compatibility)
* **Features:** Anti-block jitter, Single-tab DOM context recycling, Metadata Scraping, Regex parsing.

## 📌 Funcionalidades
1. **Google Maps Mining:** Varre múltiplos nichos e cidades do Brasil coletando nome, telefone, endereço, site e redes sociais.
2. **Instagram Validator Engine:** Navega autonomamente nos perfis para extrair metadados de audiência (`og:description`), aplicando expressões regulares para converter seguidores e aplicar filtros de corte (ex: >10k seguidores).
3. **Data Cleaning:** Higienização automática de URLs genéricas e consolidação de duplicatas de nicho.

## ⚙️ Como Executar

### Pré-requisitos
* Go 1.20+
* Chromium instalado no sistema
