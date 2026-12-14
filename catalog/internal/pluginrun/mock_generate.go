package pluginrun

//go:generate go run github.com/matryer/moq@v0.8.1 -pkg mocks -out mocks/operations_mock.go -skip-ensure ../operations Store:OperationsMock
//go:generate go run github.com/matryer/moq@v0.8.1 -pkg mocks -out mocks/snapshot_committer_mock.go -skip-ensure ../catalog SnapshotCommitter:SnapshotCommitterMock
