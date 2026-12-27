# Map Extractor

Aplicativo desktop de prospecção B2B para **Windows, macOS e Linux**. Encontra empresas em regiões marcadas no mapa, organiza os contatos, conta seguidores de perfis públicos do Instagram e exporta planilhas.

O motor é escrito em Go com Playwright e a interface, em React e TypeScript. Tudo fica no seu computador: não há servidor nem conta.

## Funcionalidades

* **Região no mapa:** busque por cidade, bairro ou endereço, clique no mapa ou informe coordenadas. Some quantas regiões quiser, com raio de 0,5 a 100 km.
* **Nichos livres:** use as sugestões, crie os seus, adicione sinônimos, exclua palavras e salve combinações.
* **Critérios de aprovação:** com ou sem telefone, website, Instagram e endereço completo. Quem não atende fica salvo como "fora dos critérios"; nada é jogado fora.
* **Extrações controláveis:** iniciar, pausar, retomar, cancelar e repetir erros, com progresso em tempo real. Cada empresa é gravada assim que é lida, então fechar o aplicativo não perde o que já foi coletado.
* **Leads:** busca instantânea, filtros combinados, ordenação, edição, observações, etiquetas, etapa comercial e ações em lote.
* **Duplicatas:** reconhecidas por identificador do Maps, telefone, site, Instagram, nome e endereço, inclusive entre extrações. Os casos duvidosos vão para revisão manual.
* **Validador de Instagram:** separa os perfis que atingem um mínimo de seguidores (10.000 por padrão).
* **Exportação:** CSV, Excel e JSON, com escolha e ordem de colunas. O CSV padrão mantém o cabeçalho das versões anteriores: `Name,Phone,Address,Website,Instagram,City,Niche`. Planilhas antigas podem ser importadas.
* **Dashboard** com indicadores e gráficos, temas escuro e claro.

## Instalação

| Sistema | Arquivo | Como usar |
| --- | --- | --- |
| Windows 10 e 11 (64 bits) | `map-extractor-<versão>-windows-instalador.exe` | Execute e siga as etapas. |
| Windows 10 e 11, sem instalar | `map-extractor-<versão>-windows-portatil.exe` | Abra com dois cliques. |
| macOS 12 ou mais recente (Intel e Apple Silicon) | `map-extractor-<versão>-macos-universal.zip` | Descompacte e abra o aplicativo. |
| Linux (64 bits), sem instalar | `map-extractor-<versão>-linux-amd64-portatil.tar.gz` | Descompacte e execute `map-extractor`. |

Baixe na página de [releases](https://github.com/JairDevsen/Map_Extractor/releases) ou veja como [gerar os pacotes](#gerar-os-pacotes).

**O que o computador precisa ter**

* Google Chrome, Chromium, Microsoft Edge ou Brave. Se não houver nenhum, use *Configurações > Navegador > Baixar Chromium próprio*.
* Windows: WebView2, que já vem no Windows 11 e na maioria dos Windows 10. O instalador o adiciona quando falta.
* Linux: GTK 3 e WebKitGTK 4.1, presentes na maioria das distribuições com interface gráfica atuais.
* Internet no primeiro uso, para baixar o componente de automação do navegador.

Os executáveis não têm assinatura digital. Por isso, o Windows pode mostrar o aviso do SmartScreen (*Mais informações > Executar assim mesmo*) e o macOS pode bloquear a primeira abertura (*Ajustes do Sistema > Privacidade e Segurança > Abrir Mesmo Assim*).

## Como usar

1. Em **Nova extração**, marque uma ou mais regiões e ajuste o raio.
2. Escolha os nichos e revise os termos que serão pesquisados.
3. Defina os critérios e clique em **Iniciar extração**.
4. Acompanhe em **Extrações** e trabalhe os contatos em **Leads**.
5. Opcionalmente, valide os seguidores e exporte.

## Limitações que você deve conhecer

* **A cobertura é aproximada.** O Google Maps lista no máximo cerca de 120 empresas por busca. O aplicativo divide a região em pontos de busca, subdivide as áreas que atingem o limite e aplica o raio à posição de cada empresa, mas não há garantia de encontrar todas.
* **Termos de uso.** O Google e o Instagram restringem a coleta automatizada em seus termos. Avalie se o seu uso é permitido. Há alternativas oficiais, como a Places API.
* **Bloqueios são respeitados.** O aplicativo não disfarça a automação, não troca de identidade, não usa proxies e não resolve CAPTCHA. Quando a fonte restringe o acesso, a extração pausa e pode ser retomada horas depois.
* **Instagram.** Só são lidos dados públicos, sem login. Com frequência o Instagram exige entrar na conta; nesses casos o perfil aparece como indisponível e, se isso se repetir, a validação pausa.
* **Páginas mudam.** Uma alteração no Google Maps pode exigir ajuste nos seletores de `internal/scraper/js.go`.
* **Mapas e endereços** usam serviços públicos gratuitos (OpenStreetMap, Photon e Nominatim), com limites de uso justo. Para uso intenso, informe servidores próprios em *Configurações*. A busca de municípios brasileiros funciona sem internet.

## Privacidade e LGPD

Telefones e perfis podem identificar pessoas, principalmente em negócios individuais. Colete só o necessário, use-os para contato comercial legítimo e apague-os quando alguém pedir. É possível excluir leads individualmente, em lote ou por completo em *Configurações > Seus dados*.

## Configuração

As opções ficam na tela **Configurações**. Os valores padrão são conservadores: um worker e intervalos entre as páginas.

| Variável de ambiente | Uso |
| --- | --- |
| `MAP_EXTRACTOR_HOME` | Guarda todos os dados na pasta indicada (modo portátil). |
| `MAP_EXTRACTOR_BROWSER` | Caminho do navegador, quando nenhum foi escolhido em Configurações. |
| `MAP_EXTRACTOR_TILES_KEY` | Chave do servidor de mapas, usada no lugar de `{key}` no endereço. Nunca é gravada. |
| `MAP_EXTRACTOR_MAPS_URL` | Troca o endereço do Google Maps pelo simulador. Só para desenvolvimento. |

Os dados ficam em:

* Windows: `%AppData%\MapExtractor`
* macOS: `~/Library/Application Support/MapExtractor`
* Linux: `~/.local/share/MapExtractor`

## Desenvolvimento

Requisitos: Go 1.26+, Node.js 22.12+ e a ferramenta do Wails:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.5
```

`wails doctor` mostra o que falta em cada sistema. No macOS são necessárias as ferramentas de linha de comando do Xcode (`xcode-select --install`). No Linux, os arquivos de desenvolvimento do GTK 3 e do WebKitGTK 4.1; acrescente também `-tags webkit2_41` aos comandos `wails` e `go`.

```bash
wails dev
```

### Simulador

Para desenvolver sem acessar serviços externos, o projeto inclui versões falsas do Maps, de sites, de perfis e do mapa:

```bash
go run ./cmd/simulador
```

Em outro terminal, abra o aplicativo com `MAP_EXTRACTOR_MAPS_URL=http://127.0.0.1:8099/maps`.

### Testes

Compile a interface antes, pois ela é embutida no executável:

```bash
cd frontend && npm ci && npm test && npm run build
```

```bash
go vet ./... && go test ./...
```

Os testes do motor abrem um navegador real contra o simulador e são ignorados se não houver nenhum.

Se as extrações pararem de encontrar dados, este teste faz uma busca pequena no Google Maps real e mostra o que deixou de ser lido:

```bash
go test -tags real -run TestRealSites -v ./internal/scraper
```

### Gerar os pacotes

```bash
go run ./cmd/empacotar
```

Gera em `dist-pacotes/` o pacote do sistema em uso. O do Windows pode ser gerado em qualquer sistema com `go run ./cmd/empacotar windows`; o instalador exige o [NSIS](https://nsis.sourceforge.io). O de macOS só pode ser gerado em um Mac.

Sem ter os três sistemas, use o GitHub: a cada envio, o fluxo *Gerar pacotes* testa o projeto e gera o arquivo de cada sistema. Ao publicar uma release com a tag da versão (por exemplo, `v2.0.0`), os arquivos são anexados a ela.

### Estrutura

| Pasta | Conteúdo |
| --- | --- |
| `main.go` | Janela e integração com o sistema |
| `frontend/` | Interface em React e TypeScript |
| `internal/app` | Casos de uso expostos à interface |
| `internal/worker` | Fila, workers, pausa e retomada |
| `internal/scraper`, `internal/browser` | Leitura das páginas e controle do navegador |
| `internal/geo`, `internal/geocode`, `internal/tiles` | Cobertura por raio, endereços e mapa |
| `internal/instagram` | Validador de seguidores |
| `internal/store`, `internal/dedupe` | Banco SQLite e duplicatas |
| `internal/exporter` | CSV, Excel e JSON |
| `internal/simulator` | Serviços falsos para testes |

## Problemas comuns

* **"Nenhum navegador encontrado":** instale um dos navegadores aceitos, informe o caminho em *Configurações > Navegador* ou baixe o Chromium próprio. Use **Testar navegador** para confirmar.
* **A extração pausou com aviso de bloqueio:** aguarde algumas horas e retome. Aumente os intervalos e use um só worker.
* **Muitas falhas seguidas:** verifique a internet e clique em **Retomar** ou **Repetir erros**.
* **Acentos trocados no Excel:** em *Configurações > Exportação*, ative a opção UTF-8 e use ponto e vírgula, ou exporte em Excel.
* **O mapa não aparece:** verifique a internet. As regiões continuam funcionando sem o desenho do mapa.
* **Linux com Wayland:** se a extração travar, desmarque *Trabalhar sem mostrar a janela do navegador*.
* **Outro problema:** o arquivo `map-extractor.log`, na pasta de dados, registra os detalhes.

## Créditos

Projeto de [JairDevsen](https://github.com/JairDevsen). Mapas © colaboradores do OpenStreetMap. Lista de municípios do pacote `municipios-brasil` (licença MIT).
