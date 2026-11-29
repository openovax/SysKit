package ports

type System interface {
	ProcessProvider
	NetworkProvider
	FileProvider
	HandleProvider
}
