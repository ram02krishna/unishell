package parser

import "testing"

const benchScript = `if [ "$UNISHELL_OS" = "linux" ]; then
  cat /var/log/app.log | grep -n "ERROR" | sort -u | wc -l > out.txt 2>&1
fi
for item in alpha beta gamma delta epsilon; do
  echo "item=${item} status=$?"
done
`

func BenchmarkParse(b *testing.B) {
	b.SetBytes(int64(len(benchScript)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tree, err := Parse(benchScript)
		if err != nil || tree == nil {
			b.Fatalf("Parse failed: %v", err)
		}
	}
}
