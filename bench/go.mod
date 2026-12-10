module github.com/oschwald/ipset/bench

go 1.26.0

replace github.com/oschwald/ipset => ../

require (
	github.com/aromatt/netipds v0.1.11
	github.com/gaissmai/bart v0.30.0
	github.com/maxmind/mmdbwriter v1.2.0
	github.com/oschwald/ipset v0.0.0-00010101000000-000000000000
	github.com/oschwald/maxminddb-golang/v2 v2.9.1
	go4.org/netipx v0.0.0-20260823151212-3075585bcbeb
)

require golang.org/x/sys v0.50.0 // indirect
