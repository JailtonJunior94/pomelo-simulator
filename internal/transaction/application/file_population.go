package application

type PopulatePomeloFilesResult struct {
	TotalProcessed      int `json:"total_processed"`
	TransactionsCreated int `json:"transactions_created"`
	PresentmentsCreated int `json:"presentments_created"`
}
