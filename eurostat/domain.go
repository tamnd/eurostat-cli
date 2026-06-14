package eurostat

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes eurostat as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/eurostat-cli/eurostat"
//
// The init below registers it; the host then dereferences eurostat:// URIs by
// routing to the operations Register installs. The same Domain also builds the
// standalone eurostat binary (see cli.NewApp).
func init() { kit.Register(Domain{}) }

// Domain is the eurostat driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "eurostat",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "eurostat",
			Short:  "A command line for the Eurostat data API.",
			Long: `A command line for the Eurostat data API (ec.europa.eu/eurostat).

eurostat reads public Eurostat statistics over plain HTTPS, shapes them into
clean records, and prints output that pipes into the rest of your tools. No API
key, nothing to run alongside it.`,
			Site: "ec.europa.eu/eurostat",
			Repo: "https://github.com/tamnd/eurostat-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// data: get dataset values as flattened records
	kit.Handle(app, kit.OpMeta{Name: "data", Group: "read", List: true,
		Summary: "Get dataset values as flattened records",
		Args:    []kit.Arg{{Name: "dataset", Help: "dataset code (e.g. demo_gind)"}}}, getData)

	// datasets: list available datasets
	kit.Handle(app, kit.OpMeta{Name: "datasets", Group: "read", List: true,
		Summary: "List available Eurostat datasets/dataflows"}, listDatasets)

	// metadata: get dataset dimension metadata
	kit.Handle(app, kit.OpMeta{Name: "metadata", Group: "read", Single: true,
		Summary: "Get dataset metadata (dimensions, labels, source)",
		Args:    []kit.Arg{{Name: "dataset", Help: "dataset code (e.g. demo_gind)"}}}, getMetadata)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := DefaultConfig()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.Timeout = cfg.Timeout
	}
	return NewClient(c), nil
}

// --- inputs ---

type dataIn struct {
	Dataset string  `kit:"arg"  help:"dataset code (e.g. demo_gind)"`
	Geo     string  `kit:"flag" help:"filter by geo code (e.g. DE)"`
	Time    string  `kit:"flag" help:"filter by time (e.g. 2022)"`
	Limit   int     `kit:"flag,inherit" help:"max records"`
	Client  *Client `kit:"inject"`
}

type datasetsIn struct {
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Client *Client `kit:"inject"`
}

type metadataIn struct {
	Dataset string  `kit:"arg"  help:"dataset code (e.g. demo_gind)"`
	Client  *Client `kit:"inject"`
}

// --- handlers ---

func getData(ctx context.Context, in dataIn, emit func(*DataRecord) error) error {
	opts := DataOptions{
		Geo:   in.Geo,
		Time:  in.Time,
		Limit: in.Limit,
	}
	records, err := in.Client.GetData(ctx, in.Dataset, opts)
	if err != nil {
		return mapErr(err)
	}
	for _, r := range records {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func listDatasets(ctx context.Context, in datasetsIn, emit func(*DatasetInfo) error) error {
	datasets, err := in.Client.ListDatasets(ctx, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, d := range datasets {
		if err := emit(d); err != nil {
			return err
		}
	}
	return nil
}

func getMetadata(ctx context.Context, in metadataIn, emit func(*Metadata) error) error {
	meta, err := in.Client.GetMetadata(ctx, in.Dataset)
	if err != nil {
		return mapErr(err)
	}
	return emit(meta)
}

// --- Resolver: pure string functions, network-free ---

// Classify turns a dataset code or Eurostat URL into (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty input")
	}
	// Strip URL prefix if present
	if strings.Contains(input, "ec.europa.eu") {
		// e.g. https://ec.europa.eu/eurostat/databrowser/view/demo_gind/default/table
		parts := strings.Split(input, "/")
		for i, p := range parts {
			if p == "view" && i+1 < len(parts) {
				return "dataset", parts[i+1], nil
			}
		}
	}
	return "dataset", strings.Trim(input, "/"), nil
}

// Locate returns the Eurostat databrowser URL for a dataset code.
func (Domain) Locate(uriType, id string) (string, error) {
	if uriType != "dataset" {
		return "", errs.Usage("eurostat has no resource type %q", uriType)
	}
	return "https://ec.europa.eu/eurostat/databrowser/view/" + id + "/default/table", nil
}

// --- helpers ---

func mapErr(err error) error {
	return err
}
