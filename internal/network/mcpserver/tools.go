package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/findings"
	"mimic/internal/network/inventory"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
)

//nolint:misspell // Portuguese tool names and descriptions.
func (s *server) register() {
	add(s, "listar_dispositivos", "Liste equipamentos por local, marca, função, caminho ou situação da leitura. Aguarde a liberação antes de ler.", false, s.devices)
	add(s, "resumo_dispositivo", "Consulte modelo, versão, cobertura, totais do inventário e achados abertos pelo ID ou nome.", false, s.summary)
	add(s, "situacao_da_fila", "Veja o que falta ler na ordem de prioridade, inclusive leituras parciais e em andamento.", false, s.pending)
	add(s, "proximo_da_fila", "Reserve por 30 minutos. Use leitura_id ao ler e gravar para renovar. Para retomar consulte faltam. Se houver base_backup_id, compare as versões.", true, s.next)
	add(s, "ler_configuracao", "Leia uma faixa numerada de um backup liberado. Só a leitura com leitura_id e token read_write registra linhas completas. Repita os parâmetros com o cursor até o fim.", false, s.read)
	add(s, "buscar_configuracao", "Busque texto literal ou expressão RE2 nas versões atuais liberadas. Até 50 resultados por página. A busca não conta como leitura.", false, s.search)
	add(s, "comparar_backups", "Compare duas versões liberadas do mesmo equipamento. Alterações com + e -, sem contar como leitura.", false, s.compare)
	add(s, "gravar_inventario", "Grave até 100 itens por lote com linhas já entregues. Repetir atualiza o mesmo item. Separe valores padrão e confira recusados.", true, s.save)
	add(s, "concluir_leitura", "Encerre a reserva. Abaixo de 100% o resultado é parcial e indica as faixas ainda necessárias.", true, s.finish)
	add(s, "consultar_inventario", "Consulte itens das versões atuais por equipamento ou tipo. Omita o equipamento para consultar todos.", false, s.inventory)
	add(s, "consultar_portas", "Portas com o comentário e os IPs de cada uma. Com texto, filtra por nome da porta, comentário ou IP. Sem equipamento, procura o texto em todos.", false, s.ports)
	add(s, "enderecos_livres", "Calcule sub-redes IPv4 que não aparecem em nenhuma configuração lida nem estão reservadas. Sem bloco, mostra os blocos onde já há ligações ponto a ponto, primeiro os do equipamento informado. Com bloco, devolve as sub-redes livres dentro dele. Use sempre esta ferramenta para sugerir IP, nunca deduza.", false, s.freeAddresses)
	add(s, "nomear_sub_rede", "Sugira um nome curto que diga para que serve uma sub-rede em uso, só com o que está nas portas dela. Nome escrito por pessoa nunca é trocado.", true, s.nameSubnet)
	add(s, "listar_caminhos", "Liste caminhos principais e de reserva por prioridade, passos e situação da leitura.", false, s.paths)
	add(s, "registrar_caminho", "Crie um caminho ditado pelo usuário com IDs na ordem dos passos. Não altera caminhos existentes.", true, s.path)
	add(s, "mapear_vizinhanca", "Liste ligações confirmadas e sugeridas da rede ou de um equipamento. Ausência de cadastro não prova ausência de ligação.", false, s.links)
	add(s, "registrar_ligacao", "Registre uma sugestão ou uma ligação informada pelo usuário na conversa. Use ligacao_id para preencher somente campos vazios.", true, s.link)
	add(s, "listar_achados", "Liste achados inclusive falsos positivos e riscos aceitos. Filtre por situação ou equipamento.", false, s.findings)
	add(s, "diagnosticar_equipamento", "Consulte agora o log e o estado de um MikroTik, quando a pessoa relatar um problema. O Mimic entra por SSH, faz de 1 a 5 consultas de uma lista fixa, só de leitura, e devolve o texto com as senhas mascaradas. Não aceita comandos. Peça de uma vez as consultas de que precisa.", true, s.diagnostic)
	add(s, "consultar_equipamento", "Rode de 1 a 5 comandos de consulta em um MikroTik com consulta_livre ligada (veja em resumo_dispositivo), quando diagnosticar_equipamento não bastar. Só print dos menus de estado, monitor com once, /ping e /tool traceroute. Filtre tabelas grandes com where. O Mimic recusa o que altera, reinicia, grava arquivo ou roda script. Nunca tente contornar uma recusa.", true, s.query)
	add(s, "consultar_medicoes", "Veja o que o Mimic mede a cada minuto, por SNMP ou lendo um Zabbix: tráfego, link e erros das portas, processador, temperatura, sinal e luz óptica. Sem porta nem sensor, mostra como está agora. Com um deles, mostra o histórico e as mudanças de configuração do período, para comparar quando o problema começou. Não entra no equipamento.", false, s.metrics)
	add(s, "listar_casos", "Liste problemas já investigados, com a causa e o que a pessoa respondeu. Consulte antes de investigar, o mesmo problema pode ter acontecido.", false, s.cases)
	add(s, "ler_caso", "Leia um caso inteiro: consultas feitas, causa, evidências e correção.", false, s.readCase)
	add(s, "abrir_caso", "Abra um caso quando a pessoa relatar um problema na rede. Informe os equipamentos envolvidos e use caso_id em diagnosticar_equipamento.", true, s.openCase)
	add(s, "concluir_caso", "Registre a causa, as evidências e a correção sugerida. Repetir substitui a conclusão anterior. Só uma pessoa aplica a correção e encerra o caso.", true, s.concludeCase)
	add(s, "iniciar_analise", "Inicie uma análise e guarde analise_id para registrar os achados e finalizar.", true, s.start)
	add(s, "finalizar_analise", "Encerre sua análise aberta registrando resumo e limitações.", true, s.end)
	add(s, "registrar_achado", "Registre ou atualize pela categoria, equipamentos e chave estável. Cite backups liberados e linhas. Inclua impacto, correção e como desfazer.", true, s.registerFinding)
}

type filters struct {
	page
	Site   string `json:"local,omitempty"`
	Vendor string `json:"marca,omitempty"`
	Role   string `json:"funcao,omitempty"`
	Path   int64  `json:"caminho_id,omitempty"`
	Status string `json:"situacao,omitempty" jsonschema:"sem_backup, aguardando_liberacao, pendente, lendo, parcial ou lido"`
}
type device struct {
	ID   int64  `json:"dispositivo_id,omitempty"`
	Name string `json:"nome,omitempty" jsonschema:"Nome do equipamento quando o ID não for conhecido"`
}
type selection struct {
	page
	device
}

func (s *server) resolve(ctx context.Context, d device, optional bool) (int64, error) {
	if d.ID > 0 && d.Name == "" {
		return d.ID, s.visible(ctx, d.ID)
	}
	if d.ID == 0 && d.Name == "" && optional {
		return 0, nil
	}
	if d.ID != 0 || strings.TrimSpace(d.Name) == "" {
		return 0, advice("Informe o ID positivo ou o nome de um equipamento.")
	}
	rows, err := s.q.MCPCandidates(ctx, strings.TrimSpace(d.Name))
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, advice("Nome não encontrado. Consulte listar_dispositivos.")
	}
	if len(rows) == 1 || strings.EqualFold(rows[0].Name, strings.TrimSpace(d.Name)) {
		return rows[0].ID, nil
	}
	var list strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&list, " %d (%s)", r.ID, truncate(r.Name, 120))
	}
	return 0, advice("Nome ambíguo. Pergunte ao usuário qual ID usar entre os candidatos" + list.String() + ".")
}

// visible refuses devices hidden from the AI with the same answer as one that does not exist.
func (s *server) visible(ctx context.Context, ids ...int64) error {
	slices.Sort(ids)
	ok, err := s.q.MCPVisible(ctx, slices.Compact(ids))
	if err == nil && !ok {
		err = pgx.ErrNoRows
	}
	return err
}

func (s *server) devices(ctx context.Context, c call, in filters) (any, error) {
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPDevices(ctx, store.MCPDevicesParams{SiteName: in.Site, VendorName: in.Vendor, DeviceRole: in.Role, PathID: in.Path, ReadingStatus: in.Status, SkipRows: skip})
	})
}
func (s *server) summary(ctx context.Context, _ call, in device) (any, error) {
	id, err := s.resolve(ctx, in, false)
	if err != nil {
		return nil, err
	}
	return s.q.MCPDevice(ctx, id)
}
func (s *server) pending(ctx context.Context, c call, in page) (any, error) {
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		rows, err := s.q.QueueList(ctx)
		if err != nil {
			return nil, err
		}
		items := []json.RawMessage{}
		for i, r := range rows {
			if i < int(skip) || r.Status == "lido" {
				continue
			}
			coverage, _ := queue.Coverage(r.LineCount, r.Delivered)
			item, _ := json.Marshal(object{"posicao": i + 1, "backup_id": r.BackupID, "dispositivo_id": r.DeviceID, "nome": r.Name, "funcao": r.Role,
				"caminho": r.PathName, "situacao": r.Status, "cobertura": coverage, "priorizado": r.BoostedAt != nil})
			items = append(items, item)
			if len(items) == 51 {
				break
			}
		}
		return items, nil
	})
}

type nextInput struct {
	page
	Reading string `json:"leitura_id,omitempty" jsonschema:"Para consultar as próximas faixas faltantes sem reservar outro arquivo"`
}

func (s *server) next(ctx context.Context, c call, in nextInput) (any, error) {
	var out object
	// A cursor on this tool always refers to the same lease.
	if in.Cursor != "" && in.Reading == "" {
		return nil, advice("Para continuar informe leitura_id e cursor.")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		var r store.ReadingQueue
		var err error
		if in.Reading == "" {
			r, err = queue.Next(ctx, q, c.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				out = object{"mensagem": "Nenhum backup disponível para reservar agora."}
				return nil
			}
		} else {
			r, err = queue.Renew(ctx, q, c.ID, in.Reading)
		}
		if err != nil {
			return err
		}
		info, err := q.QueueInfo(ctx, r.BackupID)
		if err != nil {
			return err
		}
		paths, err := q.MCPPaths(ctx, store.MCPPathsParams{Device: info.DeviceID})
		if err != nil {
			return err
		}
		links, err := q.MCPLinks(ctx, store.MCPLinksParams{Device: info.DeviceID})
		if err != nil {
			return err
		}
		if r.BaseBackupID != nil {
			if _, err := q.QueueInfo(ctx, *r.BaseBackupID); errors.Is(err, pgx.ErrNoRows) {
				r.BaseBackupID = nil
			} else if err != nil {
				return err
			}
		}
		percent, missing := queue.Coverage(info.LineCount, r.Delivered)
		out = object{"leitura_id": r.ReservationID.String(), "backup_id": r.BackupID, "base_backup_id": r.BaseBackupID, "versao": info.Version,
			"dispositivo_id": info.DeviceID, "nome": truncate(info.Name, 256), "funcao": info.Role, "marca": truncate(info.Vendor, 128), "linhas": info.LineCount,
			"reservado_ate": r.ReservedUntil, "cobertura": percent}
		if err := missingPage(c, in.Cursor, r.BackupID, missing, out); err != nil {
			return err
		}
		for key, rows := range map[string][]json.RawMessage{"caminhos": paths, "ligacoes": links} {
			n := 0
			size := 0
			for _, row := range rows {
				encoded, err := json.Marshal(row)
				if err != nil {
					return err
				}
				size += len(encoded) + 1
				if size > 6000 {
					break
				}
				n++
			}
			out[key] = rows[:n]
			if n < len(rows) {
				out["mais_contexto"] = "Consulte listar_caminhos e mapear_vizinhanca com dispositivo_id."
			}
		}
		return nil
	})
	return out, err
}

func missingPage(c call, cursor string, backupID int64, missing []queue.Span, out object) error {
	p, err := c.decode(cursor)
	if err != nil || p.Index > len(missing) || cursor != "" && p.Backup != backupID {
		return invalidCursor
	}
	end := min(p.Index+250, len(missing))
	out["faltam"] = missing[p.Index:end]
	if end < len(missing) {
		out["cursor"] = c.encode(position{Index: end, Backup: backupID})
	}
	return nil
}

type batch struct {
	Reading string           `json:"leitura_id"`
	Items   []inventory.Item `json:"itens"`
}

func (s *server) save(ctx context.Context, c call, in batch) (any, error) {
	return inventory.Save(ctx, s.db, c.ID, in.Reading, in.Items)
}

type reading struct {
	page
	Reading string `json:"leitura_id"`
}

func (s *server) finish(ctx context.Context, c call, in reading) (any, error) {
	var result queue.Result
	if in.Cursor == "" {
		var err error
		result, err = queue.Finish(ctx, s.db, c.ID, in.Reading)
		if err != nil {
			return nil, err
		}
	} else {
		// The signed continuation is bound to the finished reservation. Do not
		// consume another lease or report stale gaps if the file has been resumed.
		pos, err := c.decode(in.Cursor)
		if err != nil {
			return nil, err
		}
		partial, err := s.q.MCPPartialRanges(ctx, pos.Backup)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, advice("A leitura mudou. Confira situacao_da_fila.")
		}
		if err != nil {
			return nil, err
		}
		result.Status = "parcial"
		result.BackupID = pos.Backup
		result.Coverage, result.Missing = queue.Coverage(partial.LineCount, partial.Delivered)
	}
	out := object{"situacao": result.Status, "cobertura": result.Coverage, "backup_id": result.BackupID}
	return out, missingPage(c, in.Cursor, result.BackupID, result.Missing, out)
}

type inventoryInput struct {
	selection
	Kind string `json:"tipo,omitempty"`
}

func (s *server) inventory(ctx context.Context, c call, in inventoryInput) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPInventory(ctx, store.MCPInventoryParams{Device: id, ItemKind: in.Kind, SkipRows: skip})
	})
}

type findingFilter struct {
	selection
	Status string `json:"situacao,omitempty" jsonschema:"aberto, confirmado, falso_positivo, risco_aceito ou resolvido"`
}

func (s *server) findings(ctx context.Context, c call, in findingFilter) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPFindings(ctx, store.MCPFindingsParams{Device: id, State: in.Status, SkipRows: skip})
	})
}
func (s *server) registerFinding(ctx context.Context, c call, in findings.Input) (any, error) {
	row, err := findings.Register(ctx, s.db, c.ID, in)
	return object{"achado_id": row.ID, "situacao": row.Status}, err
}

type analysisStart struct {
	Scope string `json:"escopo"`
}

func (s *server) start(ctx context.Context, c call, in analysisStart) (any, error) {
	if strings.TrimSpace(in.Scope) == "" {
		return nil, advice("Informe o escopo da análise.")
	}
	id, err := s.q.MCPStart(ctx, store.MCPStartParams{Scope: in.Scope, TokenID: &c.ID})
	return object{"analise_id": id}, err
}

type analysisEnd struct {
	ID         int64  `json:"analise_id"`
	Summary    string `json:"resumo"`
	Unverified string `json:"nao_verificado"`
}

func (s *server) end(ctx context.Context, c call, in analysisEnd) (any, error) {
	if strings.TrimSpace(in.Summary) == "" {
		return nil, advice("Informe o resumo da análise.")
	}
	id, err := s.q.MCPFinish(ctx, store.MCPFinishParams{ID: in.ID, TokenID: &c.ID, Summary: in.Summary, NotVerified: in.Unverified})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, advice("Use o ID de uma análise aberta com o mesmo token.")
	}
	return object{"analise_id": id, "finalizada": true}, err
}
