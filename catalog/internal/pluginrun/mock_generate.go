package pluginrun

//go:generate go run github.com/matryer/moq@v0.8.1 -pkg mocks -out mocks/operations_store_mock.go -skip-ensure ../operations Store:OperationsStoreMock
