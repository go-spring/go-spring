module go-spring.org/starter-pulsar/example

go 1.26.1

require (
	go-spring.org/cloud v0.0.0
	go-spring.org/log v0.1.4
	go-spring.org/spring v1.3.4
	go-spring.org/starter-actuator v0.0.0
	go-spring.org/starter-otel v0.0.0
	go-spring.org/starter-pulsar v0.0.0
)

replace (
	go-spring.org/cloud => ../../../cloud
	go-spring.org/log => ../../../log
	go-spring.org/spring => ../../../spring
	go-spring.org/starter-actuator => ../../starter-actuator
	go-spring.org/starter-otel => ../../starter-otel
	go-spring.org/starter-pulsar => ..
	go-spring.org/stdlib => ../../../stdlib
)
