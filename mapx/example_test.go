package mapx_test

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/hay-kot/appkit/mapx"
)

var itoa = mapx.MapFunc[int, string](strconv.Itoa)

func ExampleMapFunc_Slice() {
	fmt.Println(itoa.Slice([]int{1, 2, 3}))
	fmt.Println(itoa.Slice(nil) == nil)
	// Output:
	// [1 2 3]
	// true
}

func find(id int, fail bool) (int, error) {
	if fail {
		return 0, errors.New("not found")
	}
	return id, nil
}

func ExampleMapFunc_Err() {
	s, err := itoa.Err(find(7, false))
	fmt.Printf("%q %v\n", s, err)

	s, err = itoa.Err(find(7, true))
	fmt.Printf("%q %v\n", s, err)
	// Output:
	// "7" <nil>
	// "" not found
}

func ExampleMapFunc_SliceErr() {
	list := func(fail bool) ([]int, error) {
		if fail {
			return nil, errors.New("db down")
		}
		return []int{4, 5}, nil
	}

	out, err := itoa.SliceErr(list(false))
	fmt.Println(out, err)

	out, err = itoa.SliceErr(list(true))
	fmt.Println(out == nil, err)
	// Output:
	// [4 5] <nil>
	// true db down
}
