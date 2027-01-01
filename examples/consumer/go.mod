module example.org/checkout

go 1.27.2

require (
	github.com/lib/pq v1.12.3
	inshopa.ir/engine v0.0.0
)

replace inshopa.ir/engine => ../..
