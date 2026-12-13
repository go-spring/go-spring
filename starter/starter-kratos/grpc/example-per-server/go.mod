module go-spring.org/starter-kratos/grpc/example-per-server

go 1.27

require (
	github.com/go-kratos/kratos/v2 v2.9.2
	go-spring.org/spring v1.3.4
	go-spring.org/starter-kratos v0.0.0
	google.golang.org/grpc v1.80.0
)

replace (
	go-spring.org/cloud => ../../../../cloud
	go-spring.org/log => ../../../../log
	go-spring.org/spring => ../../../../spring
	go-spring.org/starter-kratos => ../..
	go-spring.org/stdlib => ../../../../stdlib
)
