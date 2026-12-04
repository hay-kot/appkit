# mapx

```go
import "github.com/hay-kot/appkit/mapx"
```

mapx has one type, `MapFunc[T, U]`, a function from `T` to `U` with helpers for mapping slices and for passing through the `(value, error)` pair that repository calls return. Stdlib only.

Runnable versions of every snippet here are in [`example_test.go`](./example_test.go).

## Quick start

```go
toDTO := mapx.MapFunc[domain.User, api.UserResponse](func(u domain.User) api.UserResponse {
	return api.UserResponse{ID: u.ID, Name: u.Name}
})

func (s *Service) Get(ctx context.Context, id string) (api.UserResponse, error) {
	return toDTO.Err(s.repo.Find(ctx, id))
}

func (s *Service) List(ctx context.Context) ([]api.UserResponse, error) {
	return toDTO.SliceErr(s.repo.List(ctx))
}
```

`MapFunc` is a function type, so `toDTO(user)` also works directly.

## Methods

| Method | Behavior |
| --- | --- |
| `Slice(v)` | Maps every element. Returns a new slice of the same length. Nil input gives nil. Empty input gives an empty non-nil slice. |
| `Err(v, err)` | If `err != nil`, returns the zero `U` and `err` without calling the mapper. Otherwise returns `m(v), nil`. |
| `SliceErr(v, err)` | If `err != nil`, returns nil and `err` without calling the mapper. Otherwise returns `m.Slice(v), nil`. |

## Gotchas

- `Err` and `SliceErr` take the two results of another call as arguments, so write `toDTO.Err(repo.Find(ctx, id))`. Go allows a multi-value call as the whole argument list.
- The mapper cannot fail. For a mapping that can return an error, write a plain loop.
- Type arguments cannot be inferred from a bare function literal. Write `mapx.MapFunc[T, U](fn)`, or assign a typed function to a `MapFunc` variable.

## API

```go
type MapFunc[T any, U any] func(T) U

func (m MapFunc[T, U]) Slice(v []T) []U
func (m MapFunc[T, U]) Err(v T, err error) (U, error)
func (m MapFunc[T, U]) SliceErr(v []T, err error) ([]U, error)
```
