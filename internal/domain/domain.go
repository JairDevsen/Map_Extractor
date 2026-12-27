// Package domain reúne os tipos compartilhados por todas as camadas do
// aplicativo. Não depende de banco, navegador ou interface gráfica.
//
// Datas são representadas em milissegundos desde a época Unix (UTC), o que
// simplifica ordenação no banco e o transporte até a interface.
package domain

import (
	"errors"
	"time"
)

// Erros de domínio reconhecidos por mais de uma camada.
var (
	// ErrBlocked indica que a fonte de dados pediu para parar (CAPTCHA, limite
	// de requisições etc.). O aplicativo pausa; não tenta contornar.
	ErrBlocked = errors.New("a fonte de dados restringiu o acesso")
	// ErrBrowserUnavailable indica que não foi possível iniciar o navegador.
	ErrBrowserUnavailable = errors.New("navegador indisponível")
	ErrNotFound           = errors.New("registro não encontrado")
)

// NowMs devolve o instante atual em milissegundos.
func NowMs() int64 { return time.Now().UnixMilli() }

// Region é um círculo de busca definido pelo usuário.
type Region struct {
	Name     string  `json:"name"`
	City     string  `json:"city"`
	State    string  `json:"state"`
	Country  string  `json:"country"`
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
	RadiusKm float64 `json:"radiusKm"`
}

// Niche é um segmento comercial com seus termos de busca alternativos.
type Niche struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Keywords []string `json:"keywords"`
	Custom   bool     `json:"custom"`
}

// Terms devolve o nome e os sinônimos, sem repetição.
func (n Niche) Terms() []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range append([]string{n.Name}, n.Keywords...) {
		t = trim(t)
		if t == "" || seen[lower(t)] {
			continue
		}
		seen[lower(t)] = true
		out = append(out, t)
	}
	return out
}

// NicheSet é uma combinação de nichos salva para reutilização.
type NicheSet struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Niches []Niche `json:"niches"`
}

// Valores de três estados usados em critérios e filtros.
const (
	Any = ""
	Yes = "sim"
	No  = "nao"
)

// Criteria define quais empresas contam como aprovadas. Empresas reprovadas
// continuam gravadas, apenas marcadas com o motivo.
type Criteria struct {
	Phone     string `json:"phone"`
	Website   string `json:"website"`
	Instagram string `json:"instagram"`
	Address   string `json:"address"`
}

// ExtractionConfig descreve uma pesquisa completa.
type ExtractionConfig struct {
	Name            string   `json:"name"`
	Regions         []Region `json:"regions"`
	Niches          []Niche  `json:"niches"`
	ExcludeKeywords []string `json:"excludeKeywords"`
	Criteria        Criteria `json:"criteria"`
	Density         string   `json:"density"`
	MaxPerSearch    int      `json:"maxPerSearch"`
	SearchWebsites  bool     `json:"searchWebsites"`
	AutoValidate    bool     `json:"autoValidate"`
	MinFollowers    int      `json:"minFollowers"`
}

// Situações possíveis de uma extração ou tarefa.
const (
	StatusPending   = "pendente"
	StatusRunning   = "executando"
	StatusPaused    = "pausada"
	StatusDone      = "concluida"
	StatusCancelled = "cancelada"
	StatusFailed    = "erro"
)

// Counters são os totais acumulados de uma extração ou tarefa.
type Counters struct {
	Found      int `json:"found"`
	Processed  int `json:"processed"`
	NewLeads   int `json:"newLeads"`
	Approved   int `json:"approved"`
	Discarded  int `json:"discarded"`
	Duplicates int `json:"duplicates"`
	OutOfArea  int `json:"outOfArea"`
	Errors     int `json:"errors"`
}

// Extraction é uma pesquisa em qualquer estágio.
type Extraction struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Status     string           `json:"status"`
	Reason     string           `json:"reason"`
	Config     ExtractionConfig `json:"config"`
	Counters   Counters         `json:"counters"`
	TasksTotal int              `json:"tasksTotal"`
	TasksDone  int              `json:"tasksDone"`
	TasksError int              `json:"tasksError"`
	Progress   float64          `json:"progress"`
	ElapsedMs  int64            `json:"elapsedMs"`
	CreatedAt  int64            `json:"createdAt"`
	StartedAt  int64            `json:"startedAt"`
	FinishedAt int64            `json:"finishedAt"`
}

// Task é um termo pesquisado em um ponto da malha geográfica.
type Task struct {
	ID           int64    `json:"id"`
	ExtractionID int64    `json:"extractionId"`
	Niche        string   `json:"niche"`
	Term         string   `json:"term"`
	RegionIndex  int      `json:"regionIndex"`
	RegionName   string   `json:"regionName"`
	Lat          float64  `json:"lat"`
	Lng          float64  `json:"lng"`
	CellKm       float64  `json:"cellKm"`
	Depth        int      `json:"depth"`
	Status       string   `json:"status"`
	Attempts     int      `json:"attempts"`
	Listed       bool     `json:"listed"`
	Error        string   `json:"error"`
	Counters     Counters `json:"counters"`
	StartedAt    int64    `json:"startedAt"`
	FinishedAt   int64    `json:"finishedAt"`
}

// PlaceRef é um estabelecimento listado em uma busca, ainda sem detalhes.
type PlaceRef struct {
	ID      int64   `json:"id"`
	URL     string  `json:"url"`
	PlaceID string  `json:"placeId"`
	Name    string  `json:"name"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	HasGeo  bool    `json:"hasGeo"`
}

// Business são os dados públicos lidos da página de um estabelecimento.
type Business struct {
	Name      string
	Phone     string
	Address   string
	Website   string
	Instagram string
	Category  string
	PlaceID   string
	MapsURL   string
	Lat       float64
	Lng       float64
	HasGeo    bool
}

// Etapas comerciais de um lead.
const (
	LeadNew       = "novo"
	LeadQualified = "qualificado"
	LeadContacted = "contatado"
	LeadNegotiate = "negociacao"
	LeadWon       = "cliente"
	LeadLost      = "perdido"
)

// LeadStatuses lista as etapas válidas em ordem.
var LeadStatuses = []string{LeadNew, LeadQualified, LeadContacted, LeadNegotiate, LeadWon, LeadLost}

// Resultados da validação de Instagram.
const (
	InstaPending     = ""
	InstaApproved    = "aprovado"
	InstaRejected    = "rejeitado"
	InstaUnavailable = "indisponivel"
)

// Lead é uma empresa armazenada.
type Lead struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Phone         string   `json:"phone"`
	Address       string   `json:"address"`
	City          string   `json:"city"`
	State         string   `json:"state"`
	Region        string   `json:"region"`
	Niche         string   `json:"niche"`
	Category      string   `json:"category"`
	Website       string   `json:"website"`
	Instagram     string   `json:"instagram"`
	Followers     int      `json:"followers"` // -1 quando desconhecido
	InstaStatus   string   `json:"instaStatus"`
	InstaChecked  int64    `json:"instaChecked"`
	PlaceID       string   `json:"placeId"`
	MapsURL       string   `json:"mapsUrl"`
	Lat           float64  `json:"lat"`
	Lng           float64  `json:"lng"`
	HasGeo        bool     `json:"hasGeo"`
	Status        string   `json:"status"`
	Notes         string   `json:"notes"`
	Tags          []string `json:"tags"`
	Approved      bool     `json:"approved"`
	DiscardReason string   `json:"discardReason"`
	CollectedAt   int64    `json:"collectedAt"`
	UpdatedAt     int64    `json:"updatedAt"`
}

// LeadSource registra em qual pesquisa o lead apareceu.
type LeadSource struct {
	ExtractionID   int64  `json:"extractionId"`
	ExtractionName string `json:"extractionName"`
	Niche          string `json:"niche"`
	Region         string `json:"region"`
	Approved       bool   `json:"approved"`
	Reason         string `json:"reason"`
	FoundAt        int64  `json:"foundAt"`
}

// LeadDetail é o lead com seu histórico de origem.
type LeadDetail struct {
	Lead    Lead         `json:"lead"`
	Sources []LeadSource `json:"sources"`
}

// LeadFilter combina todos os filtros da tela de leads. Campos vazios não
// restringem o resultado.
type LeadFilter struct {
	Search       string   `json:"search"`
	IDs          []int64  `json:"ids"`
	ExtractionID int64    `json:"extractionId"`
	ValidationID int64    `json:"validationId"`
	Niches       []string `json:"niches"`
	Cities       []string `json:"cities"`
	Regions      []string `json:"regions"`
	Statuses     []string `json:"statuses"`
	Tags         []string `json:"tags"`
	Phone        string   `json:"phone"`
	Website      string   `json:"website"`
	Instagram    string   `json:"instagram"`
	Address      string   `json:"address"`
	MinFollowers int      `json:"minFollowers"`
	MaxFollowers int      `json:"maxFollowers"`
	InstaStatus  string   `json:"instaStatus"`
	Approval     string   `json:"approval"`   // "", sim, nao
	Duplicates   string   `json:"duplicates"` // "", sim (só suspeitos), nao (oculta suspeitos)
	SortBy       string   `json:"sortBy"`
	SortDesc     bool     `json:"sortDesc"`
	Page         int      `json:"page"`
	PageSize     int      `json:"pageSize"`
}

// LeadPage é uma página de resultados.
type LeadPage struct {
	Items []Lead `json:"items"`
	Total int    `json:"total"`
	Page  int    `json:"page"`
}

// LeadFacets são os valores disponíveis para montar os filtros.
type LeadFacets struct {
	Niches  []string `json:"niches"`
	Cities  []string `json:"cities"`
	Regions []string `json:"regions"`
	Tags    []string `json:"tags"`
}

// DuplicatePair é um par suspeito aguardando decisão do usuário.
type DuplicatePair struct {
	ID        int64  `json:"id"`
	A         Lead   `json:"a"`
	B         Lead   `json:"b"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"createdAt"`
}

// ValidationRun é uma execução do validador de Instagram.
type ValidationRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Reason       string `json:"reason"`
	MinFollowers int    `json:"minFollowers"`
	Total        int    `json:"total"`
	Analyzed     int    `json:"analyzed"`
	Approved     int    `json:"approved"`
	Rejected     int    `json:"rejected"`
	Unavailable  int    `json:"unavailable"`
	CreatedAt    int64  `json:"createdAt"`
	FinishedAt   int64  `json:"finishedAt"`
}

// ValidationItem é o resultado de um perfil.
type ValidationItem struct {
	LeadID    int64  `json:"leadId"`
	Name      string `json:"name"`
	Instagram string `json:"instagram"`
	Followers int    `json:"followers"`
	Status    string `json:"status"`
	Message   string `json:"message"`
}

// LogEntry é uma ocorrência registrada durante uma extração.
type LogEntry struct {
	ID           int64  `json:"id"`
	ExtractionID int64  `json:"extractionId"`
	TaskID       int64  `json:"taskId"`
	Level        string `json:"level"` // info, aviso, erro
	Message      string `json:"message"`
	At           int64  `json:"at"`
}

// ExportRecord registra uma exportação realizada.
type ExportRecord struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	Format    string `json:"format"`
	Rows      int    `json:"rows"`
	CreatedAt int64  `json:"createdAt"`
}

// NamedCount é um ponto de gráfico.
type NamedCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// DayCount é a evolução diária das coletas.
type DayCount struct {
	Day      string `json:"day"` // AAAA-MM-DD no fuso local
	Leads    int    `json:"leads"`
	Approved int    `json:"approved"`
}

// Dashboard reúne os indicadores da página inicial.
type Dashboard struct {
	Found         int          `json:"found"`
	Processed     int          `json:"processed"`
	Leads         int          `json:"leads"`
	Approved      int          `json:"approved"`
	Discarded     int          `json:"discarded"`
	Duplicates    int          `json:"duplicates"`
	WithPhone     int          `json:"withPhone"`
	WithWebsite   int          `json:"withWebsite"`
	WithInstagram int          `json:"withInstagram"`
	WithAddress   int          `json:"withAddress"`
	Potential     int          `json:"potential"`
	Running       int          `json:"running"`
	Queued        int          `json:"queued"`
	Paused        int          `json:"paused"`
	PendingReview int          `json:"pendingReview"`
	ByNiche       []NamedCount `json:"byNiche"`
	ByCity        []NamedCount `json:"byCity"`
	ByStatus      []NamedCount `json:"byStatus"`
	Evolution     []DayCount   `json:"evolution"`
}
