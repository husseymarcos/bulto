package compress

import (
	"bytes"
	"hash/crc32"
	"math/rand/v2"
	"testing"
)

func TestCRC32CombineEdges(t *testing.T) {
	lengths := []int{0, 1, 2, 3, 7, 8, 15, 16, 31, 32, 63, 64, 255, 256, 1024, 65537, (1 << 20) + 13}
	rng := rand.New(rand.NewPCG(1, 2))
	maxLen := lengths[len(lengths)-1]
	pool := make([]byte, maxLen+64)
	for i := range pool {
		pool[i] = byte(rng.Uint32())
	}

	for _, la := range []int{0, 1, 17, 1024} {
		a := pool[:la]
		crcA := crc32.ChecksumIEEE(a)
		for _, lb := range lengths {
			b := pool[32 : 32+lb]
			crcB := crc32.ChecksumIEEE(b)
			got := crc32Combine(crcA, crcB, len(b))
			want := crc32.Update(crcA, crc32.IEEETable, b)
			if got != want {
				t.Fatalf("crc32Combine(lenA=%d, lenB=%d) = %#08x, want %#08x", la, lb, got, want)
			}
		}
	}
}

func TestCRC32CombineProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 99))
	for i := range 200 {
		a := make([]byte, rng.IntN(4096))
		b := make([]byte, rng.IntN(4096))
		c := make([]byte, rng.IntN(4096))
		fillRandom(rng, a)
		fillRandom(rng, b)
		fillRandom(rng, c)

		crcA := crc32.ChecksumIEEE(a)
		crcB := crc32.ChecksumIEEE(b)
		crcC := crc32.ChecksumIEEE(c)

		full := bytes.Join([][]byte{a, b, c}, nil)
		want := crc32.ChecksumIEEE(full)

		left := crc32Combine(crc32Combine(crcA, crcB, len(b)), crcC, len(c))
		right := crc32Combine(crcA, crc32Combine(crcB, crcC, len(c)), len(b)+len(c))
		if left != want || right != want {
			t.Fatalf("iter %d: left=%#08x right=%#08x want=%#08x (lens %d,%d,%d)", i, left, right, want, len(a), len(b), len(c))
		}
	}
}

func TestCRC32CombineZeroAllocs(t *testing.T) {
	var sink uint32
	allocs := testing.AllocsPerRun(100, func() {
		sink ^= crc32Combine(0x12345678, 0x9abcdef0, 1<<20)
	})
	if allocs != 0 {
		t.Fatalf("crc32Combine allocated %.1f times/op, want 0", allocs)
	}
	if sink == 0xffffffff {
		t.Log("keep sink live")
	}
}

func fillRandom(rng *rand.Rand, dst []byte) {
	for i := range dst {
		dst[i] = byte(rng.Uint32())
	}
}
