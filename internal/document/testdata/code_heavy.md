# Go 代码块测试

下面的示例用于验证较短的完整代码块不会被优先从中间切开。

## Graceful Shutdown

```go
func serve(ctx context.Context, server *http.Server) error {
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	return server.ListenAndServe()
}
```

关闭信号到达后，服务先停止接收新请求，再等待正在处理的请求退出。

## 说明

如果单个代码块本身超过 Chunk Size，系统仍会按 rune 安全硬切。这是长度上限优先于结构完整性的明确降级规则。
