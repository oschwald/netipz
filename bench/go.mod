module github.com/oschwald/netipz/bench

go 1.26.0

replace github.com/oschwald/netipz => ../

require (
	github.com/aromatt/netipds v0.1.11
	github.com/gaissmai/bart v0.30.0
	github.com/maxmind/mmdbwriter v1.2.0
	github.com/oschwald/maxminddb-golang/v2 v2.10.0
	github.com/oschwald/netipz v0.0.0-00010101000000-000000000000
	go4.org/netipx v0.0.0-20260823151212-3075585bcbeb
)

require golang.org/x/sys v0.51.0 // indirect
