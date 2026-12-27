/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package injecting

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_arg"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_cond"
	"go-spring.org/spring/gs/internal/gs_dync"
	"go-spring.org/spring/gs/internal/gs_lazy"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

type Logger interface {
	Print(msg string)
}

type CtxLogger interface {
	CtxPrint(ctx context.Context, msg string)
}

type SimpleLogger struct{}

func (l SimpleLogger) Print(msg string) {}

type ZeroLogger struct {
	File string
}

func NewZeroLogger(file string) *ZeroLogger {
	return &ZeroLogger{File: file}
}

func (l *ZeroLogger) Print(msg string) {}

func (l *ZeroLogger) CtxPrint(ctx context.Context, msg string) {}

type BizLogger struct{}

func (l *BizLogger) Print(msg string) {}

type Filter interface {
	Do(ctx context.Context)
}

type FilterImpl struct{}

func (f *FilterImpl) Do(ctx context.Context) {}

type ReqFilter struct{}

func (f *ReqFilter) Do(ctx context.Context, req *http.Request) {}

type Controller struct {
	Loggers []Logger `inject:"biz,*,sys"`
	Service *Service `autowire:""`
	Filters []Filter `inject:"?"`
}

type InnerService struct {
	Filter Filter `autowire:"my_filter"`
}

type OneService struct {
	Repository *Repository `inject:""`
}

type ServiceConfig struct {
	Int int    `value:"${config.int}"`
	Str string `value:"${config.str}"`
}

type Service struct {
	InnerService
	ServiceConfig `value:"${service}"`

	OneService *OneService          `autowire:""`
	Filters    []Filter             `autowire:"my_filter?,*?"`
	Loggers    map[string]CtxLogger `inject:"*,sys?"`
	Repository *Repository          `inject:""`
	Status     int
}

func (s *Service) Destroy() {
	s.Status = 0
}

type Repository struct {
	Addr gs_dync.Value[string] `value:"${addr:=127.0.0.1:5050}"`
}

func (r *Repository) GetAddr() string {
	return r.Addr.Value()
}

type Server struct {
	addr string
	arg  ServerArg
}

type ServerArg struct {
	connTimeout  int
	readTimeout  int
	writeTimeout int
}

type ServerOption func(arg *ServerArg)

func SetConnTimeout(connTimeout int) ServerOption {
	return func(arg *ServerArg) {
		arg.connTimeout = connTimeout
	}
}

func SetReadTimeout(readTimeout int) ServerOption {
	return func(arg *ServerArg) {
		arg.readTimeout = readTimeout
	}
}

func SetWriteTimeout(writeTimeout int) ServerOption {
	return func(arg *ServerArg) {
		arg.writeTimeout = writeTimeout
	}
}

func NewServer(addr string, opts ...ServerOption) *Server {
	var arg ServerArg
	for _, opt := range opts {
		opt(&arg)
	}
	return &Server{addr: addr, arg: arg}
}

type ChildBean struct {
	Value int
}

func (b *ChildBean) Echo() {}

type TestBean struct {
	Value int
}

func (b *TestBean) NewChild() *ChildBean {
	return &ChildBean{b.Value}
}

func (b *TestBean) NewChildV2() (*ChildBean, error) {
	return &ChildBean{b.Value}, nil
}

func objectBean(i any) *gs_bean.BeanDefinition {
	return gs_bean.NewBean(reflect.ValueOf(i))
}

func provideBean(ctor any, args ...gs.Arg) *gs_bean.BeanDefinition {
	return gs_bean.NewBean(ctor, args...)
}

// refresh runs the injecting phase over beans under a background context,
// beans serving as both the roots and the full set, as extractBeans does.
func refresh(r *Injecting, beans []*gs_bean.BeanDefinition) error {
	return r.Refresh(context.Background(), beans, beans)
}

func extractBeans(beans []*gs_bean.BeanDefinition) (_, _ []*gs_bean.BeanDefinition) {
	return beans, beans
}

func TestInjecting(t *testing.T) {

	t.Run("success", func(t *testing.T) {
		r := New(flatten.MapProperties(map[string]any{
			"spring": map[string]any{
				"force-autowire-is-nullable": true,
			},
			"logger": map[string]any{
				"biz": map[string]any{
					"file": "biz.log",
				},
			},
			"server": map[string]any{
				"enable": map[string]any{
					"write-timeout": true,
				},
			},
			"service": map[string]any{
				"config": map[string]any{
					"int": 100,
					"str": "hello",
				},
			},
		}))

		myFilter := &FilterImpl{}

		c := &Controller{}
		s := &struct {
			Server  *Server  `inject:""`
			Service *Service `autowire:""`
		}{}

		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(myFilter).Name("my_filter").As[Filter](),
			objectBean(&ReqFilter{}).Name("my_filter"),
			objectBean(&Repository{}),
			objectBean(c).DependsOn(
				gs.BeanIDFor[*Service](),
			),
			objectBean(&Service{}).DestroyMethod("Destroy").Init(func(s *Service) {
				s.Status = 1
			}),
			provideBean(func() OneService { return OneService{} }),
			objectBean(&SimpleLogger{}).Name("rpc"),
			provideBean(func() Logger { return SimpleLogger{} }).Name("sys"),
			provideBean(NewZeroLogger, gs_arg.Tag("${logger.biz.file}")).
				As[Logger]().As[CtxLogger]().
				Name("biz"),
			objectBean(&BizLogger{}).Name("biz"),
			provideBean(
				NewServer,
				gs_arg.Value("127.0.0.1:9090"),
				gs_arg.Bind(SetReadTimeout, gs_arg.Value(50)).Condition(
					gs_cond.OnProperty("server.enable.read-timeout"),
				),
				gs_arg.Bind(SetWriteTimeout, gs_arg.Value(100)).Condition(
					gs_cond.OnProperty("server.enable.write-timeout").HavingValue("true"),
				),
				gs_arg.Bind(SetConnTimeout, gs_arg.Value(100)).Condition(
					gs_cond.OnBean[Logger]("biz"),
				),
			),
		}

		{
			p := objectBean(&TestBean{Value: 100})
			c := provideBean((*TestBean).NewChild, p)
			beans = append(beans, p, c)
		}

		err := refresh(r, beans)
		assert.That(t, err).Nil()

		time.Sleep(time.Millisecond * 50)

		assert.That(t, len(c.Loggers)).Equal(2)
		assert.That(t, s.Service.Status).Equal(1)
		assert.That(t, s.Service.Filter).Equal(myFilter)
		assert.That(t, s.Service.Int).Equal(100)
		assert.That(t, s.Service.Str).Equal("hello")
		assert.That(t, s.Server.addr).Equal("127.0.0.1:9090")
		assert.That(t, s.Server.arg.connTimeout).Equal(100)
		assert.That(t, s.Server.arg.readTimeout).Equal(0)
		assert.That(t, s.Server.arg.writeTimeout).Equal(100)

		err = r.RefreshProperties(context.Background(), flatten.MapProperties(map[string]any{
			"spring": map[string]any{
				"force-autowire-is-nullable": true,
			},
			"logger": map[string]any{
				"biz": map[string]any{
					"file": "biz.log",
				},
			},
			"server": map[string]any{
				"enable": map[string]any{
					"write-timeout": true,
				},
			},
			"service": map[string]any{
				"config": map[string]any{
					"int": 100,
					"str": "hello",
				},
			},
			"addr": "0.0.0.0:5050",
		}))
		assert.That(t, err).Nil()

		assert.That(t, s.Service.Repository.Addr.Value()).Equal("0.0.0.0:5050")

		r.Close(context.Background())

		assert.That(t, s.Service.Status).Equal(0)
	})

	t.Run("wire error - primitive type", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				A int `autowire:""`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("int is not a valid injection target type")
	})

	t.Run("wire error - ambiguous bean for single value", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Logger Logger `autowire:""`
			})),
			objectBean(&SimpleLogger{}).Name("a").As[Logger](),
			objectBean(&SimpleLogger{}).Name("b").As[Logger](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("found 2 beans")
	})

	t.Run("wire error - wildcard for single value", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Logger Logger `autowire:"*"`
			})),
			objectBean(&SimpleLogger{}).As[Logger](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("the \\* wildcard is not allowed for single bean injection")
	})

	t.Run("wire error - nullable wildcard for single value", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Logger Logger `autowire:"*?"`
			})),
			objectBean(&SimpleLogger{}).As[Logger](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("the \\* wildcard is not allowed for single bean injection")
	})

	t.Run("wire error - slice", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				A []int `autowire:""`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("\\[]int is not a valid injection target type")
	})

	t.Run("wire error - invalid collection pattern", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"*,*"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("more than one \\* in collection")
	})

	t.Run("wire error - ambiguous bean for collection", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"biz,*"`
			})),
			objectBean(&ZeroLogger{}).Name("biz").As[Logger](),
			objectBean(&SimpleLogger{}).Name("biz").As[Logger](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("found 2 beans")
	})

	t.Run("wire error - duplicate bean for collection", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"biz,biz"`
			})),
			objectBean(&ZeroLogger{}).Name("biz").As[Logger](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("duplicate bean")
	})

	t.Run("wire error - no matching beans", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:""`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("no bean of type injecting.Logger is registered")
	})

	t.Run("wire error - bean not found", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"sys"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("no bean")
	})

	t.Run("wire error - init failure", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"sys"`
			})),
			objectBean(&SimpleLogger{}).Init(func(*SimpleLogger) error {
				return errutil.Explain(nil, "init error")
			}).As[Logger]().Name("sys"),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("init error")
	})

	t.Run("wire error - invalid tag", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"${"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("invalid syntax: unmatched braces in .*")
	})

	t.Run("wire error - invalid collection tag", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Loggers []Logger `autowire:"*?,${"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("invalid syntax: unmatched braces in .*")
	})

	t.Run("wire error - collection with no matches", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			Loggers [3]Logger `autowire:"*?"`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(&SimpleLogger{}).As[Logger](),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.Loggers).Equal([3]Logger{nil, nil, nil})
	})

	t.Run("wire error - missing property", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&SimpleLogger{}).DependsOn(
				gs.BeanIDFor[*ZeroLogger](),
			),
			provideBean(NewZeroLogger),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches(`property "" is not set`)
	})

	t.Run("wire error - missing required dependencies", func(t *testing.T) {
		r := New(flatten.MapProperties(map[string]any{
			"spring": map[string]any{
				"force-autowire-is-nullable": true,
			},
		}))
		s := struct {
			Logger *ZeroLogger `inject:""`
		}{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(&s),
			provideBean(NewZeroLogger),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.Logger).Equal((*ZeroLogger)(nil))
	})

	t.Run("wire error - provider returning error - 1", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := struct {
			Logger *ZeroLogger `inject:""`
		}{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(&s),
			provideBean(func() (*ZeroLogger, error) {
				return nil, errutil.Explain(nil, "init error")
			}),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("init error")
	})

	t.Run("wire error - provider returning error - 2", func(t *testing.T) {
		r := New(flatten.MapProperties(map[string]any{
			"spring": map[string]any{
				"force-autowire-is-nullable": true,
			},
		}))
		s := struct {
			Logger *ZeroLogger `inject:""`
		}{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(&s),
			provideBean(func() (*ZeroLogger, error) {
				return nil, errutil.Explain(nil, "init error")
			}),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.Logger).Equal((*ZeroLogger)(nil))
	})

	t.Run("wire error - provider returning error - 3", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			provideBean(func() (*ZeroLogger, error) {
				return nil, nil
			}),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("wire .* returned nil")
	})

	t.Run("no beans", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		err := refresh(r, nil)
		assert.That(t, err).Nil()
	})

	t.Run("wire error - malformed tag", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				Int int `value:"int"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("invalid syntax tag 'int'")
	})

	t.Run("wire error - struct - missing properties", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				ServiceConfig
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("property \"config.int\" is not set")
	})

	t.Run("wire error - struct - missing prefixed properties", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(new(struct {
				ServiceConfig `value:"${svr}"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("property \"svr.config.int\" is not set")
	})

	t.Run("wire error - embedded pointer value tag", func(t *testing.T) {
		type Config struct {
			Value int `value:"${value:=1}"`
		}
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&struct {
				*Config `value:"${config}"`
			}{}),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("target should be a value type")
	})

	t.Run("wire error - destruction failure", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&SimpleLogger{}).Destroy(func(l *SimpleLogger) error {
				return errutil.Explain(nil, "destroy error")
			}),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		r.Close(context.Background())
	})

	t.Run("map injection", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&ZeroLogger{}).Name("logger1").As[CtxLogger](),
			objectBean(&ZeroLogger{}).Name("logger2").As[CtxLogger](),
			objectBean(new(struct {
				Loggers map[string]CtxLogger `inject:"*"`
			})),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
	})

	t.Run("map injection non string key returns error", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&ZeroLogger{}).Name("1").As[CtxLogger](),
			objectBean(new(struct {
				Loggers map[int]CtxLogger `inject:"*"`
			})),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("map key should be string")
	})

	t.Run("slice injection keeps explicit order", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		z := &ZeroLogger{}
		a := &SimpleLogger{}
		s := new(struct {
			Loggers []Logger `inject:"z,a"`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(a).Name("a").As[Logger](),
			objectBean(z).Name("z").As[Logger](),
			objectBean(s),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, len(s.Loggers)).Equal(2)
		assert.That(t, s.Loggers[0]).Equal(z)
		assert.That(t, s.Loggers[1]).Equal(a)
	})
}

func TestWireTag(t *testing.T) {

	t.Run("empty", func(t *testing.T) {
		tag := parseWireTag("")
		assert.That(t, tag).Equal(WireTag{})
		assert.That(t, tag.String()).Equal("")
	})

	t.Run("only name", func(t *testing.T) {
		tag := parseWireTag("a")
		assert.That(t, tag).Equal(WireTag{beanName: "a"})
		assert.That(t, tag.String()).Equal("a")
	})

	t.Run("only nullable", func(t *testing.T) {
		tag := parseWireTag("?")
		assert.That(t, tag).Equal(WireTag{nullable: true})
		assert.That(t, tag.String()).Equal("?")
	})

	t.Run("name and nullable", func(t *testing.T) {
		tag := parseWireTag("a?")
		assert.That(t, tag).Equal(WireTag{beanName: "a", nullable: true})
		assert.That(t, tag.String()).Equal("a?")
	})

	t.Run("tags - single", func(t *testing.T) {
		tags := []WireTag{
			{"a", true},
		}
		assert.That(t, toWireString(tags)).Equal("a?")
	})

	t.Run("tags - multiple", func(t *testing.T) {
		tags := []WireTag{
			{"a", true},
			{"b", false},
		}
		assert.That(t, toWireString(tags)).Equal("a?,b")
	})

	t.Run("tags - mixed nullable", func(t *testing.T) {
		tags := []WireTag{
			{"a", true},
			{"b", false},
			{"c", true},
		}
		assert.That(t, toWireString(tags)).Equal("a?,b,c?")
	})
}

type A struct {
	B *B `autowire:""`
}

type B struct {
	C *C `autowire:""`
}

type C struct {
	A *A `autowire:"?"`
	D *D `autowire:"?"`
}

type D struct {
	E *E `autowire:""`
}

type E struct {
	c *C
	g *G
}

func NewE(c *C, g *G) *E {
	return &E{c: c, g: g}
}

type F struct {
	G *G `autowire:""`
}

type G struct {
	e *E
}

func NewG(e *E) *G {
	return &G{e: e}
}

type H struct {
	i *I `autowire:""`
}

func NewH(i *I) *H {
	return &H{i: i}
}

type I struct {
	J *J `autowire:""`
}

type J struct {
	H gs_lazy.Lazy[*H] `autowire:""`
}

func NewJ() *J {
	return &J{}
}

func TestCircularBean(t *testing.T) {

	t.Run("not truly circular - object", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			A *A `autowire:""`
			B *B `autowire:""`
			C *C `autowire:""`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(&A{}),
			objectBean(&B{}),
			objectBean(&C{}),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.A.B).Equal(s.B)
		assert.That(t, s.B.C).Equal(s.C)
		assert.That(t, s.C.A).Equal(s.A)
	})

	t.Run("not truly circular - constructor", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			C *C `autowire:""`
			D *D `autowire:""`
			E *E `autowire:""`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(&C{}),
			objectBean(&D{}),
			provideBean(NewE, gs_arg.Index(1, gs_arg.Tag("?"))),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.C.D).Equal(s.D)
		assert.That(t, s.D.E).Equal(s.E)
		assert.That(t, s.E.c).Equal(s.C)
	})

	t.Run("found circular - direct", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			provideBean(NewE, gs_arg.Tag("?")),
			objectBean(&F{}),
			provideBean(NewG),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("circular autowire dependency detected")
	})

	t.Run("circular resolved via lazy", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		beans := []*gs_bean.BeanDefinition{
			provideBean(NewH),
			objectBean(&I{}),
			provideBean(NewJ),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Nil()
	})

	t.Run("found circular - lazy", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			H *H `autowire:""`
			I *I `autowire:""`
			J *J `autowire:""`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			provideBean(NewH),
			objectBean(&I{}),
			provideBean(NewJ),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, s.H.i).Equal(s.I)
		assert.That(t, s.I.J).Equal(s.J)
		assert.That(t, s.J.H.Get()).Equal(s.H)
	})
}

type Counter struct {
	count int
}

func (c *Counter) Incr() int {
	c.count++
	return c.count
}

type DestroyA struct {
	Counter *Counter `autowire:""`
	value   int
}

type DestroyB struct {
	Counter *Counter `autowire:""`
	value   int
}

func (d *DestroyB) Destroy() {
	d.value = d.Counter.Incr()
}

type DestroyC struct {
	Counter  *Counter  `autowire:""`
	DestroyD *DestroyD `autowire:""`
	value    int
}

type DestroyD struct {
	Counter  *Counter  `autowire:""`
	DestroyE *DestroyE `autowire:""`
}

type DestroyE struct {
	Counter *Counter `autowire:""`
	value   int
}

func (d *DestroyE) Destroy() {
	d.value = d.Counter.Incr()
}

func TestDestroy(t *testing.T) {

	t.Run("independent", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			DestroyA *DestroyA `autowire:""`
			DestroyB *DestroyB `autowire:""`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(&Counter{}),
			objectBean(&DestroyA{}).Destroy(func(d *DestroyA) {
				d.value = d.Counter.Incr()
			}),
			objectBean(&DestroyB{}).DestroyMethod("Destroy"),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		r.Close(context.Background())
		assert.That(t, s.DestroyA.value == 1 || s.DestroyA.value == 2).True()
		assert.That(t, s.DestroyB.value == 1 || s.DestroyB.value == 2).True()
	})

	t.Run("dependency", func(t *testing.T) {
		r := New(flatten.NewProperties(nil))
		s := new(struct {
			DestroyC *DestroyC `autowire:""`
			DestroyE *DestroyE `autowire:""`
		})
		beans := []*gs_bean.BeanDefinition{
			objectBean(s),
			objectBean(&Counter{}),
			objectBean(&DestroyC{}).Destroy(func(d *DestroyC) {
				d.value = d.Counter.Incr()
			}),
			objectBean(&DestroyD{}),
			objectBean(&DestroyE{}).DestroyMethod("Destroy"),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		r.Close(context.Background())
		assert.That(t, s.DestroyC.value).Equal(1)
		assert.That(t, s.DestroyE.value).Equal(2)
	})
}

type DyncValue struct {
	Value gs_dync.Value[int] `value:"${:=3}"`
}

func TestDyncValue(t *testing.T) {

	t.Run("without dync value", func(t *testing.T) {
		release := make(chan string, 2)

		r := New(flatten.MapProperties(map[string]any{}))

		b1 := objectBean(&SimpleLogger{}).Name("biz")
		runtime.AddCleanup(&b1, func(s string) {
			release <- s
		}, "biz")

		b2 := objectBean(&SimpleLogger{}).Name("sys")
		runtime.AddCleanup(&b2, func(s string) {
			release <- s
		}, "sys")

		beans := []*gs_bean.BeanDefinition{b1, b2}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, r.props).Nil()

		runtime.GC()
		released := make(map[string]struct{})
		timeout := time.After(time.Second)
		for len(released) < 2 {
			select {
			case s := <-release:
				released[s] = struct{}{}
			case <-timeout:
				t.Fatal("timeout waiting for cleanup")
			}
		}
		assert.That(t, released).Equal(map[string]struct{}{
			"biz": {},
			"sys": {},
		})
	})

	t.Run("with dync value", func(t *testing.T) {
		r := New(flatten.MapProperties(map[string]any{}))
		beans := []*gs_bean.BeanDefinition{
			objectBean(&DyncValue{}).Name("biz"),
			objectBean(&SimpleLogger{}).Name("sys"),
		}
		err := refresh(r, beans)
		assert.That(t, err).Nil()
		assert.That(t, r.props).NotNil()
	})
}

func TestInjectionErrorFormat(t *testing.T) {
	// Config -> Service -> Repo (missing)
	type Repo struct{}
	type Service struct {
		Repo *Repo `autowire:""`
	}
	type Config struct {
		Service *Service `autowire:""`
	}

	// Register Config and Service, but missing Repo
	cfg := objectBean(&Config{}).Name("config")
	svc := objectBean(&Service{}).Name("service")

	beans := []*gs_bean.BeanDefinition{cfg, svc}
	roots, _ := extractBeans(beans)
	r := New(flatten.NewProperties(nil))
	err := r.Refresh(context.Background(), roots, beans)
	assert.That(t, err).NotNil()

	// The failure is reported as an InjectionError carrying the bean whose
	// field could not be wired (Service, the direct parent of the lookup).
	var e *gs.InjectionError
	assert.That(t, errors.As(err, &e)).True()
	assert.String(t, err.Error()).Matches(`cannot wire bean service\(\): field Repo: no bean of type \*injecting\.Repo is registered; register one with gs\.Provide.*"\?" tag \(wiring path: config\(\) -> service\(\)\)`)
	assert.That(t, e.Bean).Equal("service()")
	assert.That(t, e.Unwrap()).NotNil()
}

// --- Lazy-typed slots -------------------------------------------------------

type lazyTarget struct {
	N int `value:"${lazy_n:=7}"`
}

type lazyFieldHolder struct {
	Target gs_lazy.Lazy[*lazyTarget] `autowire:"lazy_target"`
}

type lazyCtorHolder struct {
	Target gs_lazy.Lazy[*lazyTarget]
}

func NewLazyCtorHolder(t gs_lazy.Lazy[*lazyTarget]) *lazyCtorHolder {
	return &lazyCtorHolder{Target: t}
}

type lazyNullableHolder struct {
	Target gs_lazy.Lazy[*lazyTarget] `autowire:"lazy_target?"`
}

type lazyMutualA struct {
	B gs_lazy.Lazy[*lazyMutualB] `autowire:"lazy_b"`
}
type lazyMutualB struct {
	A gs_lazy.Lazy[*lazyMutualA] `autowire:"lazy_a"`
}

// TestLazyType pins the Lazy slot: it is handed out unfilled during wiring and
// filled once every bean is wired, so a constructor (not just a field) can
// depend on a value that cannot exist at construction time.
func TestLazyType(t *testing.T) {
	t.Run("field slot", func(t *testing.T) {
		holder := &lazyFieldHolder{}
		target := &lazyTarget{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(holder),
			objectBean(target).Name("lazy_target"),
		}
		r := New(flatten.NewProperties(nil))
		assert.Error(t, refresh(r, beans)).Nil()
		assert.That(t, holder.Target.Get()).Equal(target)
	})

	t.Run("constructor slot", func(t *testing.T) {
		target := &lazyTarget{}
		holder := provideBean(NewLazyCtorHolder, gs_arg.Tag("lazy_target"))
		beans := []*gs_bean.BeanDefinition{
			holder,
			objectBean(target).Name("lazy_target"),
		}
		r := New(flatten.NewProperties(nil))
		assert.Error(t, refresh(r, beans)).Nil()
		got := holder.GetValue().Interface().(*lazyCtorHolder)
		assert.That(t, got.Target.Get()).Equal(target)
	})

	t.Run("resolves a bean nothing else pulled", func(t *testing.T) {
		holder := &lazyFieldHolder{}
		target := &lazyTarget{}
		roots := []*gs_bean.BeanDefinition{objectBean(holder)}
		beans := []*gs_bean.BeanDefinition{
			objectBean(holder),
			objectBean(target).Name("lazy_target"),
		}
		r := New(flatten.NewProperties(nil))
		assert.Error(t, r.Refresh(context.Background(), roots, beans)).Nil()
		assert.That(t, target.N).Equal(7) // constructed (value tag applied) by resolution
		assert.That(t, holder.Target.Get()).Equal(target)
	})

	t.Run("mutual slots", func(t *testing.T) {
		a := &lazyMutualA{}
		b := &lazyMutualB{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(a).Name("lazy_a"),
			objectBean(b).Name("lazy_b"),
		}
		r := New(flatten.NewProperties(nil))
		assert.Error(t, refresh(r, beans)).Nil()
		assert.That(t, a.B.Get()).Equal(b)
		assert.That(t, b.A.Get()).Equal(a)
	})

	t.Run("missing target fails wiring", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{objectBean(&lazyFieldHolder{})}
		r := New(flatten.NewProperties(nil))
		err := refresh(r, beans)
		assert.That(t, err).NotNil()
		assert.String(t, err.Error()).Contains("lazy dependency in field Target cannot be resolved")
		assert.String(t, err.Error()).Contains("no bean")
	})

	t.Run("nullable target fills zero", func(t *testing.T) {
		holder := &lazyNullableHolder{}
		beans := []*gs_bean.BeanDefinition{objectBean(holder)}
		r := New(flatten.NewProperties(nil))
		assert.Error(t, refresh(r, beans)).Nil()
		assert.That(t, holder.Target.Get()).Equal((*lazyTarget)(nil))
	})
}

// --- Lazy slot edge cases ---------------------------------------------------

type lazyEdgeSvc interface{ Name() string }

type lazyEdgeSvcImpl struct{}

func (lazyEdgeSvcImpl) Name() string { return "impl" }

// lazyEdgeUnexported exercises the patchutil path: an unexported slot field.
type lazyEdgeUnexported struct {
	target gs_lazy.Lazy[*lazyTarget] `autowire:"lazy_edge_target"`
}

func (e *lazyEdgeUnexported) get() *lazyTarget { return e.target.Get() }

type lazyEdgeIface struct {
	Target gs_lazy.Lazy[lazyEdgeSvc] `autowire:"lazy_edge_svc"`
}

type lazyEdgeSelf struct {
	Me gs_lazy.Lazy[*lazyEdgeSelf] `autowire:"lazy_edge_self"`
}

// lazyEdgeBadTarget: the slot's type argument is not a bean type.
type lazyEdgeBadTarget struct {
	Target gs_lazy.Lazy[int] `autowire:"lazy_edge_bad"`
}

// lazyByTypeHolder selects its slot by type, so two beans of that type are
// ambiguous at resolution.
type lazyByTypeHolder struct {
	Target gs_lazy.Lazy[*lazyTarget] `autowire:""`
}

// lazyStaleTag writes the removed ",lazy" marker: it is now an ordinary tag.
type lazyStaleTag struct {
	Target gs_lazy.Lazy[*lazyTarget] `autowire:"lazy_target,lazy"`
}

// TestLazyTypeEdges pins the slot's boundary behavior.
func TestLazyTypeEdges(t *testing.T) {
	newInjector := func() *Injecting {
		return New(flatten.NewProperties(nil))
	}

	t.Run("unexported field", func(t *testing.T) {
		holder := &lazyEdgeUnexported{}
		target := &lazyTarget{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(holder),
			objectBean(target).Name("lazy_edge_target"),
		}
		assert.Error(t, newInjector().Refresh(context.Background(), beans, beans)).Nil()
		assert.That(t, holder.get()).Equal(target)
	})

	t.Run("interface target", func(t *testing.T) {
		holder := &lazyEdgeIface{}
		impl := &lazyEdgeSvcImpl{}
		beans := []*gs_bean.BeanDefinition{
			objectBean(holder),
			objectBean(impl).Name("lazy_edge_svc").As[lazyEdgeSvc](),
		}
		assert.Error(t, newInjector().Refresh(context.Background(), beans, beans)).Nil()
		assert.That(t, holder.Target.Get()).Equal(lazyEdgeSvc(impl))
	})

	t.Run("self reference", func(t *testing.T) {
		self := &lazyEdgeSelf{}
		beans := []*gs_bean.BeanDefinition{objectBean(self).Name("lazy_edge_self")}
		assert.Error(t, newInjector().Refresh(context.Background(), beans, beans)).Nil()
		assert.That(t, self.Me.Get()).Equal(self)
	})

	t.Run("IsSet tracks wiring", func(t *testing.T) {
		holder := &lazyFieldHolder{}
		assert.That(t, holder.Target.IsSet()).False()
		beans := []*gs_bean.BeanDefinition{
			objectBean(holder),
			objectBean(&lazyTarget{}).Name("lazy_target"),
		}
		assert.Error(t, newInjector().Refresh(context.Background(), beans, beans)).Nil()
		assert.That(t, holder.Target.IsSet()).True()
	})

	t.Run("non-bean target rejected", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{objectBean(&lazyEdgeBadTarget{})}
		err := newInjector().Refresh(context.Background(), beans, beans)
		assert.That(t, err).NotNil()
		assert.String(t, err.Error()).Contains("is not a bean type")
	})

	t.Run("ambiguous target", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{
			objectBean(&lazyByTypeHolder{}),
			objectBean(&lazyTarget{}).Name("lazy_target_a"),
			objectBean(&lazyTarget{}).Name("lazy_target_b"),
		}
		err := newInjector().Refresh(context.Background(), beans, beans)
		assert.That(t, err).NotNil()
		assert.String(t, err.Error()).Contains("found 2 beans")
	})

	t.Run("removed lazy tag is not special", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{
			objectBean(&lazyStaleTag{}),
			objectBean(&lazyTarget{}).Name("lazy_target"),
		}
		err := newInjector().Refresh(context.Background(), beans, beans)
		assert.That(t, err).NotNil()
		assert.String(t, err.Error()).Contains("lazy_target,lazy")
		assert.String(t, err.Error()).Contains("no bean")
	})

	t.Run("constructor nullable", func(t *testing.T) {
		holder := provideBean(NewLazyCtorHolder, gs_arg.Tag("?"))
		beans := []*gs_bean.BeanDefinition{holder}
		assert.Error(t, newInjector().Refresh(context.Background(), beans, beans)).Nil()
		got := holder.GetValue().Interface().(*lazyCtorHolder)
		assert.That(t, got.Target.Get()).Equal((*lazyTarget)(nil))
	})
}

// TestMain keeps the log output out of the test output; tests that assert on
// it swap log.Stdout back in, and turn on the decision trace via
// GS_BEAN_WIRE_LOG where they assert on it.
func TestMain(m *testing.M) {
	log.Stdout = io.Discard
	os.Exit(m.Run())
}

// captureWireLog routes the default console appender into a buffer for the
// duration of the test. Decision lines only appear when the test also sets
// GS_BEAN_WIRE_LOG (see enableWireLog).
func captureWireLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := log.Stdout
	log.Stdout = &buf
	t.Cleanup(func() { log.Stdout = old })
	return &buf
}

// enableWireLog turns on the detailed bean decision trace for one test.
func enableWireLog(t *testing.T) {
	t.Helper()
	t.Setenv(gs.BeanWireLogEnv, "1")
}

// findLine returns the first captured line containing every key.
func findLine(t *testing.T, out string, keys ...string) string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if slices.ContainsFunc(keys, func(k string) bool { return !strings.Contains(line, k) }) {
			continue
		}
		return line
	}
	t.Fatalf("no log line contains %v in:\n%s", keys, out)
	return ""
}

type wireLogHolder struct {
	Filter  Filter   `autowire:"my_filter"`
	Filters []Filter `autowire:""`
	Missing Logger   `autowire:"none?"`
}

func TestWiringDecisionLog(t *testing.T) {

	t.Run("off by default", func(t *testing.T) {
		t.Setenv(gs.BeanWireLogEnv, "")
		buf := captureWireLog(t)
		r := New(flatten.NewProperties(nil))
		holder := objectBean(&wireLogHolder{})
		beans := []*gs_bean.BeanDefinition{
			holder,
			objectBean(&FilterImpl{}).Name("my_filter").As[Filter](),
		}
		assert.Error(t, refresh(r, beans)).Nil()
		out := buf.String()

		// The phase lines stay at Info, but the per-bean decisions are off.
		assert.String(t, out).Contains("wiring beans")
		assert.String(t, out).Contains("wiring beans complete")
		assert.That(t, strings.Contains(out, "bean matched")).False()
		assert.That(t, strings.Contains(out, "wire bean")).False()
	})

	t.Run("success trace", func(t *testing.T) {
		enableWireLog(t)
		buf := captureWireLog(t)
		r := New(flatten.NewProperties(nil))
		holder := objectBean(&wireLogHolder{})
		beans := []*gs_bean.BeanDefinition{
			holder,
			objectBean(&FilterImpl{}).Name("my_filter").As[Filter](),
			objectBean(&ReqFilter{}).Name("my_filter"),
		}
		assert.Error(t, refresh(r, beans)).Nil()
		out := buf.String()

		assert.String(t, out).Contains("wiring beans")
		assert.String(t, out).Contains("wiring beans complete")

		// Every decision line carries the tag and the owner, so the trace can
		// be read backwards from any selected bean to who asked for it.
		for _, msg := range []string{"bean matched", "beans collected", "bean not found (nullable)"} {
			findLine(t, out, msg, "_app_bean_wire", "owner="+holder.String())
		}

		matched := findLine(t, out, "bean matched", "type=injecting.Filter", "tag=my_filter")
		assert.String(t, matched).Contains("candidates=[\"my_filter(")
		assert.String(t, matched).Contains("bean=my_filter(")

		collected := findLine(t, out, "beans collected", "type=[]injecting.Filter")
		assert.String(t, collected).Contains("beans=[\"my_filter(")

		wired := findLine(t, out, "wire bean", "bean="+holder.String(), "depth=1")
		assert.String(t, wired).Contains("path=[\"" + holder.String())

		// The name filter dropped ReqFilter: it must appear in no selection.
		assert.That(t, strings.Contains(findLine(t, out, "bean matched"), "ReqFilter")).False()
	})

	t.Run("failure trace", func(t *testing.T) {
		enableWireLog(t)
		buf := captureWireLog(t)
		r := New(flatten.NewProperties(nil))
		inner := objectBean(&InnerService{})
		outer := objectBean(new(struct {
			Inner *InnerService `autowire:""`
		})).Name("outer")
		beans := []*gs_bean.BeanDefinition{
			outer, inner,
			objectBean(&FilterImpl{}).Name("my_filter").As[Filter](),
			objectBean(&FilterImpl{}).Name("my_filter").As[Filter](),
		}
		err := refresh(r, beans)
		assert.Error(t, err).Matches("found 2 beans")
		out := buf.String()

		ambiguity := findLine(t, out, "bean ambiguity", "owner="+inner.String(), "type=injecting.Filter")
		assert.That(t, strings.Count(ambiguity, "my_filter(")).Equal(2)

		// The error carries the wiring path at the failure point: outer ->
		// inner, the path that pulled the failing injection point in.
		assert.String(t, err.Error()).Contains(`(wiring path: outer() -> InnerService())`)
	})
}

func TestWiringDecisionLogLazyAndDependsOn(t *testing.T) {

	t.Run("lazy slot keeps its owner", func(t *testing.T) {
		enableWireLog(t)
		buf := captureWireLog(t)
		holder := objectBean(&lazyByTypeHolder{})
		beans := []*gs_bean.BeanDefinition{
			holder,
			objectBean(&lazyTarget{}).Name("lazy_target"),
		}
		assert.Error(t, New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)).Nil()

		// The slot is resolved after the holder finished wiring, so the
		// stack is empty by then; the owner must still point at the holder.
		line := findLine(t, buf.String(), "bean matched", "owner="+holder.String(), "type=*injecting.lazyTarget")
		assert.String(t, line).Contains("bean=lazy_target(")
	})

	t.Run("unmet depends on fails", func(t *testing.T) {
		enableWireLog(t)
		buf := captureWireLog(t)
		holder := objectBean(&wireLogHolder{}).Name("holder").
			DependsOn(gs.BeanID{Name: "no_such_bean", Type: reflect.TypeFor[*Filter]()})
		beans := []*gs_bean.BeanDefinition{
			holder,
			objectBean(&FilterImpl{}).Name("my_filter").As[Filter](),
		}
		err := New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches("no matching bean is registered")
		assert.String(t, err.Error()).Contains("holder()")
		assert.String(t, err.Error()).Contains("no_such_bean")

		line := findLine(t, buf.String(), "depends on resolved", "owner=holder()", "bean_id=no_such_bean")
		assert.String(t, line).Contains("beans=[]")
	})
}

type explainDb interface{ Ping() }

type explainMySQL struct{}

func (*explainMySQL) Ping() {}

type explainPostgres struct{}

func (*explainPostgres) Ping() {}

type explainSvc struct {
	DB explainDb `autowire:"db"`
}

func TestInjectionErrorExplainMissing(t *testing.T) {

	newSvc := func() *gs_bean.BeanDefinition {
		return objectBean(&explainSvc{}).Name("svc")
	}
	mysql := func() *gs_bean.BeanDefinition {
		return objectBean(&explainMySQL{}).Name("mysql").As[explainDb]()
	}
	postgres := func() *gs_bean.BeanDefinition {
		return objectBean(&explainPostgres{}).Name("postgres").As[explainDb]()
	}

	t.Run("disabled by a property condition, property set", func(t *testing.T) {
		// Resolving drops MySQL and records the condition; injecting reads it.
		db := mysql().Condition(gs_cond.OnProperty("db.enabled").HavingValue("true"))
		db.SetStatus(gs_bean.StatusDeleted)
		db.SetRejectedBy(gs_cond.OnProperty("db.enabled").HavingValue("true"))
		beans := []*gs_bean.BeanDefinition{newSvc(), db}
		err := New(flatten.MapProperties(map[string]any{
			"db": map[string]any{"enabled": "false"},
		})).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`field DB: the bean mysql\(\) of type injecting\.explainDb is registered but disabled by condition OnProperty\(name=db\.enabled,havingValue=true\), property "db\.enabled" is "false"; satisfy the condition, or make this injection optional with the "\?" tag`)
	})

	t.Run("disabled by a property condition, property unset", func(t *testing.T) {
		db := mysql().Condition(gs_cond.OnProperty("db.enabled"))
		db.SetStatus(gs_bean.StatusDeleted)
		db.SetRejectedBy(gs_cond.OnProperty("db.enabled"))
		beans := []*gs_bean.BeanDefinition{newSvc(), db}
		err := New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`the bean mysql\(\) of type injecting\.explainDb is registered but disabled by condition OnProperty\(name=db\.enabled\), property "db\.enabled" is unset`)
	})

	t.Run("wrong name", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{newSvc(), mysql(), postgres()}
		err := New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`no bean named "db" of type injecting\.explainDb is registered, the beans of this type are named \[mysql, postgres\]; use one of those names in the tag`)
	})

	t.Run("name exists but the type is not exported", func(t *testing.T) {
		beans := []*gs_bean.BeanDefinition{newSvc(), objectBean(&explainMySQL{}).Name("db")}
		err := New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`the bean "db" \(\*injecting\.explainMySQL\) is registered but does not export injecting\.explainDb; add \.As\[injecting\.explainDb\]\(\) to its definition`)
	})

	t.Run("disabled by a compound condition lists every property", func(t *testing.T) {
		db := mysql().Condition(gs_cond.Not(gs_cond.OnProperty("db.enabled")))
		db.SetStatus(gs_bean.StatusDeleted)
		db.SetRejectedBy(gs_cond.Not(gs_cond.OnProperty("db.enabled")))
		beans := []*gs_bean.BeanDefinition{newSvc(), db}
		err := New(flatten.MapProperties(map[string]any{
			"db": map[string]any{"enabled": "true"},
		})).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`disabled by condition Not\(OnProperty\(name=db\.enabled\)\), property "db\.enabled" is "true"`)
	})

	t.Run("disabled by OnBean says why the condition finds nothing", func(t *testing.T) {
		server := mysql().Name("server")
		server.SetStatus(gs_bean.StatusDeleted)
		server.SetRejectedBy(gs_cond.OnBeanID(gs.BeanID{Type: reflect.TypeFor[*explainPostgres]()}))
		beans := []*gs_bean.BeanDefinition{newSvc(), server}
		err := New(flatten.NewProperties(nil)).
			Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`the bean server\(\) of type injecting\.explainDb is registered but disabled by condition OnBean\(selector=\{Type:\*injecting\.explainPostgres\}\), and no bean of type \*injecting\.explainPostgres is registered; satisfy the condition`)
	})

	t.Run("ambiguous", func(t *testing.T) {
		svc := objectBean(&struct {
			DB explainDb `autowire:""`
		}{}).Name("svc")
		beans := []*gs_bean.BeanDefinition{svc, mysql(), postgres()}
		err := New(flatten.NewProperties(nil)).Refresh(context.Background(), beans, beans)
		assert.Error(t, err).Matches(`cannot wire bean svc\(\): field DB: found 2 beans of type injecting\.explainDb: \[mysql\(\), postgres\(\)\]; register them under conditions so that only one is active, or name the one you want in the tag`)
	})
}
