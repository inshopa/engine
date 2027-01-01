# Independent checkout test host

This nested Go module imports the public Engine packages. It loads a test-private
PostgreSQL baseline in a fresh schema on the disposable test database. Recovery opens a new connection using only the attempt ID and database address.
It supplies identity, the authorized method, database transactions, a simulated
transport and an outbox destination. It has no production login or HTTP listener.

With ENGINE_TEST_DATABASE_URL set by the isolated architecture harness, run
`GOWORK=off GOPROXY=off go test -mod=readonly -race -v -count=1 .` here.
The local module replacement tests the checked-out source, independent of the
Cloud workspace. It does not check release availability.

TestZibal commits placement and replays the same purchase. After a lost inquiry
it discards the in-memory attempt, reloads evidence from SQL, then checks the
charge, reservation, available stock and paid occurrence after replay.
TestRetryUsesPurchaseSnapshot changes the catalog price and checks both the
amount of the retry and the unchanged quantity of the original reservation.

TestMellat saves the verified receipt before settlement, loses the first
settlement response and reopens the database. It resumes settlement without
another verification. Both recovery tests count starts, charges, consumed
reservations and paid events separately. The independent consumer is sequential.
