package lexer

import "testing"

const benchInput = `if [ "$UNISHELL_OS" = "linux" ]; then
  cat /var/log/app.log | grep -n "ERROR" | sort -u | wc -l > out.txt 2>&1
fi
for item in alpha beta gamma delta epsilon; do
  echo "item=${item} status=$?"
done
`

func BenchmarkLex(b *testing.B) {
	b.SetBytes(int64(len(benchInput)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		toks, err := Lex(benchInput)
		if err != nil || len(toks) == 0 {
			b.Fatalf("Lex failed: %v", err)
		}
	}
}
