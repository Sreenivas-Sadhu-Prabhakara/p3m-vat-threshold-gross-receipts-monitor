package vatwatch

// Item is one step of moving from non-VAT to VAT.
type Item struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Basis is "code" where the step rests on a section of the Tax Code named
	// in Cite, "bir" where it rests on a BIR form or regulation named in Cite,
	// and "practice" where it is ordinary good sense with no rule behind it.
	Basis string `json:"basis"`
	Cite  string `json:"cite"`
	Done  bool   `json:"done"`
}

// checklist is the shift-to-VAT list, in the order the steps are usually done.
// Each step names only an instrument that exists; where a filing mechanic or a
// deadline might have moved, the detail says to check it.
var checklist = []Item{
	{
		Key:    "confirm-figure",
		Title:  "Confirm the figure from your own invoices",
		Detail: "Total your sales invoices for the twelve months up to the crossing date, leaving out only sales that are VAT-exempt in their own right under another paragraph of section 109(1). The threshold is per taxpayer: every branch and every line of business under your TIN adds up.",
		Basis:  "code",
		Cite:   "NIRC sec. 236(G)(1); sec. 109(1)",
	},
	{
		Key:    "form-1905",
		Title:  "Update your registration from non-VAT to VAT",
		Detail: "File BIR Form 1905 (Application for Registration Information Update) with the Revenue District Office where you are registered, or through the BIR's online registration system where your RDO accepts it, changing your tax type from percentage tax to VAT. Do it by the register-by date shown above; check the current deadline with your RDO.",
		Basis:  "bir",
		Cite:   "BIR Form 1905; NIRC sec. 236(G)(2)",
	},
	{
		Key:    "new-cor",
		Title:  "Collect the updated Certificate of Registration",
		Detail: "Your Certificate of Registration (BIR Form 2303) should now list value-added tax among your tax types. Display it at the place of business and note the effective date — enter it under Settings so this tool knows you are registered.",
		Basis:  "bir",
		Cite:   "BIR Form 2303",
	},
	{
		Key:    "vat-invoices",
		Title:  "Switch to VAT invoices",
		Detail: "A VAT-registered seller issues a VAT invoice for every sale, showing the VAT as a separate amount and the seller's TIN with the VAT-registered marking. Ask your accredited printer for a new Authority to Print (BIR Form 1906), or have your cash register, POS or invoicing software re-configured. Ask your RDO what to do with unused non-VAT invoices; do not keep issuing them.",
		Basis:  "code",
		Cite:   "NIRC sec. 113; sec. 237; BIR Form 1906",
	},
	{
		Key:    "inventory-count",
		Title:  "Count your stock on the day you become VAT-liable",
		Detail: "A person who becomes liable to VAT is allowed a transitional input tax on beginning inventory: 2% of its value, or the actual VAT paid on it, whichever is higher. It can only be claimed from an inventory list taken at the changeover, so count goods, materials and supplies that day and keep the supplier invoices. Check how and when the list is to be filed.",
		Basis:  "code",
		Cite:   "NIRC sec. 111(A)",
	},
	{
		Key:    "reprice",
		Title:  "Decide your prices",
		Detail: "Decide whether your prices absorb the VAT or rise by it, then update price lists, menus, open quotations and contracts. An invoice that does not show the VAT separately is generally treated as already including it, so a price left unchanged means the tax comes out of your margin.",
		Basis:  "practice",
	},
	{
		Key:    "last-2551q",
		Title:  "File the last percentage tax return",
		Detail: "Percentage tax under section 116 covers your sales up to the day before VAT starts. File the quarterly percentage tax return (BIR Form 2551Q) for that final stretch so the non-VAT period is closed off cleanly.",
		Basis:  "bir",
		Cite:   "NIRC sec. 116; BIR Form 2551Q",
	},
	{
		Key:    "first-2550q",
		Title:  "Put the quarterly VAT return on the calendar",
		Detail: "VAT is declared on the quarterly VAT return (BIR Form 2550Q), due within twenty-five days after the close of each taxable quarter. Mark the first one that falls after your effective date, and check the current filing and payment channel.",
		Basis:  "code",
		Cite:   "NIRC sec. 114(A); BIR Form 2550Q",
	},
	{
		Key:    "input-vat-records",
		Title:  "Start collecting suppliers' VAT invoices",
		Detail: "Input tax can be credited against the VAT you charge only when it is backed by a VAT invoice made out to your registered name and TIN. Tell your suppliers, and file every purchase invoice from the effective date.",
		Basis:  "code",
		Cite:   "NIRC sec. 110",
	},
	{
		Key:    "books",
		Title:  "Add VAT to your books",
		Detail: "Open output VAT and input VAT accounts, and keep sales and purchases in a form that supports the quarterly return and any summary lists of sales and purchases the BIR requires of you. Check the current requirement with your bookkeeper.",
		Basis:  "practice",
	},
	{
		Key:    "eight-percent",
		Title:  "Sole proprietors and professionals: settle the 8% option",
		Detail: "The 8% income tax on gross sales is open only while gross sales and receipts for the year do not exceed the VAT threshold. Once they do, income tax for the year goes back to the graduated rates. Ask your accountant how tax already paid at 8% is credited and what percentage tax is due for the months before VAT.",
		Basis:  "code",
		Cite:   "NIRC sec. 24(A)(2)(b)",
	},
	{
		Key:    "tell-customers",
		Title:  "Tell your regular customers",
		Detail: "Business customers need your VAT invoice to claim their own input tax, and some will withhold differently once you are VAT-registered. A short notice with your effective date saves a month of corrected invoices.",
		Basis:  "practice",
	},
}

// ChecklistItems returns the shift-to-VAT list with the owner's ticks applied.
func (l *Ledger) ChecklistItems() []Item {
	out := make([]Item, len(checklist))
	copy(out, checklist)
	for i := range out {
		out[i].Done = l.Checklist[out[i].Key]
	}
	return out
}

func isChecklistKey(key string) bool {
	for _, item := range checklist {
		if item.Key == key {
			return true
		}
	}
	return false
}
