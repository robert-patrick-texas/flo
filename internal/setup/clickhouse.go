package setup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/config"
)

// logs are the tables that ClickHouse writes about itself. As shipped many of them grow without end. flo keeps a week of
// three. The settings must be there before the first start: later the old tables stay, as query_log_0.
var (
	logsKept    = []string{"query_log", "part_log", "error_log"}
	logsRemoved = []string{"text_log", "trace_log", "query_thread_log", "query_views_log", "query_metric_log", "metric_log", "asynchronous_metric_log",
		"processors_profile_log", "opentelemetry_span_log", "asynchronous_insert_log", "session_log", "zookeeper_log", "aggregated_zookeeper_log",
		"zookeeper_connection_log", "background_schedule_pool_log", "s3queue_log", "blob_storage_log", "backup_log", "user_query_log", "delta_lake_metadata_log", "iceberg_metadata_log"}
)

const (
	clickhouseFile = "/etc/clickhouse-server/config.d/flo.xml"
	usersFile      = "/etc/clickhouse-server/users.d/flo.xml"
)

func tcpPort(port uint16) string { return fmt.Sprintf("<tcp_port>%d</tcp_port>", port) }

// clickhouseServer is clickhouseFile. config.xml itself stays as shipped: an edit of it stops all updates of ClickHouse.
func clickhouseServer(port uint16) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<!-- Written by flo setup, which writes it again. Only the native port is open, and only on this server. -->
<clickhouse>
    <listen_host remove="remove"/>
    <listen_host>127.0.0.1</listen_host>
    %s
    <http_port remove="remove"/>
    <mysql_port remove="remove"/>
    <postgresql_port remove="remove"/>
    <interserver_http_port remove="remove"/>
    <logger><level>warning</level><size>100M</size><count>5</count></logger>
    <max_server_memory_usage_to_ram_ratio>0.6</max_server_memory_usage_to_ram_ratio>
`, tcpPort(port))
	for _, t := range logsKept {
		fmt.Fprintf(&b, "    <%s><ttl>event_date + INTERVAL 7 DAY DELETE</ttl></%s>\n", t, t)
	}
	for _, t := range logsRemoved {
		fmt.Fprintf(&b, "    <%s remove=\"remove\"/>\n", t)
	}
	b.WriteString("</clickhouse>\n")
	return b.String()
}

// clickhouseUsers is usersFile: one user who writes and one who reads. The user "default", who has no password as
// shipped, goes. readonly is 2: each question of flo sets its own limits of time and memory.
func clickhouseUsers(c *config.Config, write, read string) string {
	var b strings.Builder
	b.WriteString(`<!-- Written by flo setup, which writes it again. -->
<clickhouse>
    <profiles><flo_read><readonly>2</readonly></flo_read></profiles>
    <users>
        <default remove="remove"/>
`)
	own := []string{c.Text("clickhouse.database"), c.Text("clickhouse.demo_database")}
	for _, u := range []struct {
		name, password, profile, rights string
		beside                          []string
	}{{c.Text("clickhouse.user"), write, "default", "ALL", chstore.Rights}, {c.Text("clickhouse.read_user"), read, "flo_read", "SELECT", chstore.ReaderRights}} {
		fmt.Fprintf(&b, "        <%s>\n            <password_sha256_hex>%x</password_sha256_hex>\n            <networks><ip>127.0.0.1</ip></networks>\n            <profile>%s</profile>\n            <quota>default</quota>\n            <grants>\n",
			u.name, sha256.Sum256([]byte(u.password)), u.profile)
		for _, db := range own {
			fmt.Fprintf(&b, "                <query>GRANT %s ON %s.*</query>\n", u.rights, db)
		}
		for _, r := range u.beside {
			fmt.Fprintf(&b, "                <query>GRANT %s</query>\n", r)
		}
		fmt.Fprintf(&b, "            </grants>\n        </%s>\n", u.name)
	}
	b.WriteString("    </users>\n</clickhouse>\n")
	return b.String()
}

// password reads the password in a file, or makes the file.
func (h *Host) password(path, group string) (string, error) {
	text, err := h.Read(path)
	if err != nil {
		return "", err
	}
	if text = strings.TrimSpace(text); text == "" {
		text = rand.Text() + rand.Text()
	}
	_, err = h.write(file{path, text + "\n", "root:" + group, 0o640})
	return text, err
}

// flowDatabase gives ClickHouse the settings of flo, and starts it.
func (h *Host) flowDatabase(ctx context.Context, c *config.Config) error {
	at, err := local(c)
	if err != nil {
		return err
	}
	if err := h.flowUsers(c); err != nil {
		return err
	}
	changed, err := h.write(file{clickhouseFile, clickhouseServer(at.Port()), "clickhouse:clickhouse", 0o400})
	if err != nil {
		return err
	}
	action := "start"
	if changed {
		action = "restart"
	}
	if _, err := h.Run(ctx, "systemctl", action, "clickhouse-server"); err != nil {
		return fmt.Errorf("the flow database does not start: journalctl -u clickhouse-server says why: %w", err)
	}
	return h.answers(ctx, c)
}

// flowUsers writes the two users of ClickHouse, which reads them again by itself.
func (h *Host) flowUsers(c *config.Config) error {
	// flo-worker is in the group flo-collector. flo-api is not, and gets only the user who reads.
	write, err := h.password(c.Text("clickhouse.password_file"), "flo-collector")
	if err != nil {
		return err
	}
	read, err := h.password(c.Text("clickhouse.read_password_file"), "flo-api")
	if err != nil {
		return err
	}
	_, err = h.write(file{usersFile, clickhouseUsers(c, write, read), "clickhouse:clickhouse", 0o400})
	return err
}

// FlowRights gives the users of the flow database the rights of this release: an update can need more than flo setup gave.
func (h *Host) FlowRights(ctx context.Context, c *config.Config) error {
	if !h.Exists(usersFile) {
		return nil // flo setup has not run yet
	}
	if err := h.flowUsers(c); err != nil || !h.Active(ctx, "clickhouse-server") {
		return err
	}
	// The services start after this. When it takes longer they start all the same, and flo doctor names what is missing.
	_ = Wait(ctx, 10*time.Second, func() error {
		lacks, err := LacksRights(ctx, c)
		if err == nil && len(lacks) > 0 {
			err = errors.New("ClickHouse has not read its users again yet")
		}
		return err
	})
	return nil
}

// LacksRights names what the users of flo need beside their own databases, and may not do.
func LacksRights(ctx context.Context, c *config.Config) (lacks []string, err error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if lacks, err = lacksOf(ctx, c, false, chstore.Rights); err != nil {
		return nil, err
	}
	reader, err := lacksOf(ctx, c, true, chstore.ReaderRights)
	for _, r := range reader {
		lacks = append(lacks, r+" for "+c.Text("clickhouse.read_user"))
	}
	return lacks, err
}

func lacksOf(ctx context.Context, c *config.Config, read bool, rights []string) (lacks []string, err error) {
	o, err := chdb.OptionsFrom(c, read)
	if err != nil {
		return nil, err
	}
	o.Conns = 1
	pool, err := chdb.Open(ctx, o)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	for _, r := range rights {
		var has proto.ColUInt8
		if err := pool.Do(ctx, ch.Query{Body: "CHECK GRANT " + r, Result: proto.Results{{Name: "result", Data: &has}}}); err != nil {
			return nil, err
		}
		if has.Rows() == 0 || has.Row(0) == 0 {
			lacks = append(lacks, r)
		}
	}
	return lacks, nil
}

// answers waits until both users can sign in.
func (h *Host) answers(ctx context.Context, c *config.Config) error {
	if h.Root != "" {
		return nil // a test has no server
	}
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	for _, read := range []bool{false, true} {
		o, err := chdb.OptionsFrom(c, read)
		if err != nil {
			return err
		}
		for {
			_, err := Ask(ctx, o, "SELECT toUInt64(1) AS n")
			if err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("the flow database started, and does not let the user %s in: look at /var/log/clickhouse-server/clickhouse-server.err.log: %w", o.User, err)
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	return nil
}

// Ask puts one question to the flow database, over a connection of its own.
func Ask(ctx context.Context, o chdb.Options, sql string) (uint64, error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	o.Conns = 1
	if o.Read {
		o.Database = "default" // flod makes the database of flo later
	}
	pool, err := chdb.Open(ctx, o)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	return chdb.Number(ctx, pool, sql)
}

// local gives the address of the flow database when it is on this server: flo setup installs no other.
func local(c *config.Config) (netip.AddrPort, error) {
	at := netip.MustParseAddrPort(c.Text("clickhouse.address")) // the config has checked it
	if at.Addr() != netip.MustParseAddr("127.0.0.1") {
		return at, fmt.Errorf("clickhouse.address is %s, and flo setup installs the flow database on this server at 127.0.0.1. Take the option out", at)
	}
	return at, nil
}
