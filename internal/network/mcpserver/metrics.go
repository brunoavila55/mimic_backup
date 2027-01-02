//nolint:misspell // Portuguese tool fields and messages.
package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"mimic/internal/network/metrics"
	"mimic/internal/network/store"
)

type metricsInput struct {
	device
	Port   string `json:"porta,omitempty" jsonschema:"Nome exato da porta, para ver o histórico dela"`
	Sensor string `json:"sensor,omitempty" jsonschema:"Tipo de medida, para ver o histórico dela: cpu, memoria, temperatura, tensao, potencia, sinal, ruido, ccq, airmax, clientes, taxa_tx, taxa_rx, optica_rx ou optica_tx"`
	Hours  int    `json:"horas,omitempty" jsonschema:"Período do histórico: 1, 6, 24 (padrão), 168, 720 ou 8760"`
	Item   string `json:"item,omitempty" jsonschema:"Só para equipamento lido por Zabbix: parte do nome de qualquer item do host. Um achado traz o histórico, e vários trazem a lista"`
}

const mostPorts = 80

func mega(bps *float32) any {
	if bps == nil {
		return nil
	}
	return tidy(float64(*bps) / 1e6)
}

// unknown has nothing when Mimic did not count.
func unknown(n int64) any {
	if n < 0 {
		return nil
	}
	return n
}

func tidy(v float64) float64 { return math.Round(v*100) / 100 }

// metrics shows what the SNMP readings say: how the device is now or the history of one thing.
func (s *server) metrics(ctx context.Context, _ call, in metricsInput) (any, error) {
	id, err := s.resolve(ctx, in.device, false)
	if err != nil {
		return nil, err
	}
	if in.Port != "" && in.Sensor != "" || in.Item != "" && in.Port+in.Sensor != "" {
		return nil, advice("Peça a porta, o sensor ou o item, um de cada vez.")
	}
	hours := cmp.Or(in.Hours, 24)
	step, ok := metrics.Spans[hours]
	if !ok {
		return nil, advice("Use horas 1, 6, 24, 168, 720 ou 8760.")
	}
	m, err := s.q.GetMetrics(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.AccessID == nil && m.ZabbixID == nil {
		return nil, advice("O Mimic não lê as medidas deste equipamento. Uma pessoa pode ligar o monitoramento na ficha dele, em Monitoramento.")
	}
	out := object{"dispositivo_id": id, "origem": "snmp", "medido_em": m.ReadAt, "problema": m.Problem}
	if m.ZabbixID != nil {
		out["origem"] = "zabbix"
	}
	if in.Item != "" {
		if m.ZabbixID == nil {
			return nil, advice("Só equipamento lido por Zabbix tem itens. Use porta ou sensor.")
		}
		if err := s.item(ctx, out, *m.ZabbixID, m.ZabbixHost, strings.TrimSpace(in.Item), hours, step); err != nil {
			return nil, explained(err)
		}
		return out, nil
	}
	ports, err := s.q.DevicePorts(ctx, id)
	if err != nil {
		return nil, err
	}
	sensors, err := s.q.DeviceSensors(ctx, id)
	if err != nil {
		return nil, err
	}
	// People write anything in the comment of a port.
	notes := make([]string, len(ports), len(ports)+1)
	for i, p := range ports {
		notes[i] = p.Alias
	}
	notes = append(notes, m.About)
	if err := s.reader.HideEach(ctx, notes); err != nil {
		return nil, err
	}
	switch {
	case in.Port != "":
		i := slices.IndexFunc(ports, func(p store.DevicePortsRow) bool { return strings.EqualFold(p.Name, strings.TrimSpace(in.Port)) })
		if i < 0 {
			return nil, advice("Porta não encontrada. Chame sem porta para ver os nomes.")
		}
		p := ports[i]
		out["porta"], out["comentario"], out["com_link"], out["velocidade_mbps"], out["erros_24h"] = p.Name, notes[i], p.Up, p.SpeedMbps, unknown(p.Errors)
		out["unidade"] = "Mb/s"
		for name, series := range map[string]*int64{"entrada": p.InID, "saida": p.OutID} {
			if series == nil {
				continue
			}
			if out[name], err = s.history(ctx, *series, hours, step, 1e6); err != nil {
				return nil, err
			}
		}
	case in.Sensor != "":
		list := []object{}
		for _, x := range sensors {
			if x.Kind != in.Sensor || len(list) == 8 {
				continue
			}
			h, err := s.history(ctx, x.ID, hours, step, 1)
			if err != nil {
				return nil, err
			}
			list = append(list, object{"parte": x.Instance, "agora": tidy(float64(x.Value)), "historico": h})
		}
		if len(list) == 0 {
			return nil, advice("Este equipamento não informa essa medida. Chame sem sensor para ver as que existem.")
		}
		out["sensor"], out["unidade"], out["partes"] = in.Sensor, unit(in.Sensor), list
	default:
		if m.UptimeS != nil {
			out["ligado_ha_horas"] = *m.UptimeS / 3600
		}
		out["sobre"] = notes[len(ports)]
		list := make([]object, 0, min(len(ports), mostPorts))
		for i, p := range ports[:min(len(ports), mostPorts)] {
			list = append(list, object{"porta": p.Name, "comentario": notes[i], "com_link": p.Up, "velocidade_mbps": p.SpeedMbps, "entrada_mbps": mega(p.InBps), "saida_mbps": mega(p.OutBps), "erros_24h": unknown(p.Errors)})
		}
		values := []object{}
		for _, x := range sensors {
			values = append(values, object{"sensor": x.Kind, "parte": x.Instance, "valor": tidy(float64(x.Value)), "unidade": unit(x.Kind)})
		}
		out["portas"], out["sensores"] = list, values
		if len(ports) > mostPorts {
			out["aviso"] = fmt.Sprintf("Mostrando %d de %d portas. Peça uma pelo nome para ver as outras.", mostPorts, len(ports))
		}
		return out, nil
	}
	changes, err := s.q.ConfigChanges(ctx, store.ConfigChangesParams{DeviceID: &id, UploadedAt: time.Now().Add(-time.Duration(hours) * time.Hour)})
	if err != nil {
		return nil, err
	}
	versions := []object{}
	for _, c := range changes {
		versions = append(versions, object{"versao": c.Version, "backup_id": c.ID, "guardada_em": c.UploadedAt})
	}
	out["mudancas_de_configuracao"] = versions
	return out, nil
}

func unit(kind string) string {
	switch kind {
	case metrics.CPU, metrics.Memory, metrics.Quality, metrics.AirMax:
		return "%"
	case metrics.Temperature:
		return "°C"
	case metrics.Voltage:
		return "V"
	case metrics.Power:
		return "W"
	case metrics.Signal, metrics.Noise, metrics.OpticalRx, metrics.OpticalTx:
		return "dBm"
	case metrics.TxRate, metrics.RxRate:
		return "b/s"
	}
	return ""
}

// history is short enough for an AI to read: at most about 50 moments, each with the mean and the peak.
func (s *server) history(ctx context.Context, series int64, hours, step int, scale float64) (object, error) {
	// The step of the screens, or a multiple of it.
	wide := step * max(1, int(math.Ceil(float64(hours)*3600/float64(step)/48)))
	all, wide, err := s.charts.History(ctx, []int64{series}, time.Now().Add(-time.Duration(hours)*time.Hour), wide)
	if err != nil {
		return nil, explained(err)
	}
	return summary(all[series], wide, scale), nil
}

// explained tells the AI what it can tell the person.
func explained(err error) error {
	if known := metrics.Explain(err); known != nil {
		return advice(known.Error())
	}
	return err
}

func summary(points []metrics.Point, wide int, scale float64) object {
	if len(points) == 0 {
		return object{"pontos": []any{}}
	}
	low, high, sum := points[0], points[0], 0.0
	rows := make([][3]any, len(points))
	for i, p := range points {
		if p.Low < low.Low {
			low = p
		}
		if p.High > high.High {
			high = p
		}
		sum += float64(p.Mean)
		rows[i] = [3]any{p.At.Format(time.RFC3339), tidy(float64(p.Mean) / scale), tidy(float64(p.High) / scale)}
	}
	return object{
		"menor": tidy(float64(low.Low) / scale), "menor_em": low.At, "maior": tidy(float64(high.High) / scale), "maior_em": high.At,
		"media": tidy(sum / float64(len(points)) / scale), "colunas": []string{"inicio", "media", "maior"}, "minutos_por_ponto": wide / 60, "pontos": rows,
	}
}

// item searches what Zabbix measures in a host. The names come from there, so they are masked too.
func (s *server) item(ctx context.Context, out object, server int64, host, search string, hours, step int) error {
	z, err := metrics.OpenZabbix(ctx, s.q, server)
	if err != nil {
		return err
	}
	const most = 40
	found, err := s.charts.Zabbix.Items(ctx, z, host, search, most)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(found, func(i metrics.Item) bool { return strings.EqualFold(i.Name, search) }); i >= 0 {
		found = found[i : i+1]
	}
	names := make([]string, len(found))
	for i := range found {
		names[i] = found[i].Name
	}
	if err := s.reader.HideEach(ctx, names); err != nil {
		return err
	}
	switch len(found) {
	case 0:
		return advice("Nenhum item do Zabbix com esse nome. Tente outra parte do nome, como ele está no Zabbix.")
	case 1:
		wide := step * max(1, int(math.Ceil(float64(hours)*3600/float64(step)/48)))
		points, wide, err := s.charts.ItemHistory(ctx, server, found[0], time.Now().Add(-time.Duration(hours)*time.Hour), wide)
		if err != nil {
			return err
		}
		out["item"], out["unidade"], out["agora"], out["historico"] = names[0], found[0].Units, found[0].Value, summary(points, wide, 1)
	default:
		list := make([]object, len(found))
		for i, f := range found {
			list[i] = object{"item": names[i], "agora": f.Value, "unidade": f.Units, "medido_em": f.At}
		}
		out["itens"] = list
		if len(found) == most {
			out["aviso"] = "Há mais itens. Escreva uma parte maior do nome."
		}
	}
	return nil
}
