package service

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const qualityCandyExpected = 21

// 只读取协议字段。证明中可能有中间数值、反例和任意排版，不参与核对。
func parseQualityCandy(text string) (*ModelQualityCandyAnswer, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &fields) != nil || fields == nil {
		return nil, errors.New("需要单个完整 JSON 对象，请检查渠道是否支持结构化输出")
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	if err := qualityCheckJSONValue(decoder, 0); err != nil {
		return nil, err
	}
	if fields["proof"] == nil || fields["final_answer"] == nil {
		return nil, errors.New("必须同时返回 proof 和 final_answer")
	}
	if len(fields) != 2 {
		return nil, errors.New("包含协议之外的字段")
	}
	answer := &ModelQualityCandyAnswer{ExpectedAnswer: qualityCandyExpected}
	if string(fields["proof"]) == "null" || json.Unmarshal(fields["proof"], &answer.Proof) != nil {
		return nil, errors.New("proof 必须是字符串")
	}
	if json.Unmarshal(fields["final_answer"], &answer.FinalAnswer) != nil {
		return nil, errors.New("final_answer 必须是整数或 null")
	}
	return answer, nil
}

func assessStructuredCandy(result *ModelQualityResult) (string, string) {
	answer := result.Candy.FinalAnswer
	verdict, score, confidence := "unknown", 1, 0.0
	reason := "模型未给出确定答案（final_answer 为 null）"
	if answer != nil {
		verdict, score, confidence = "degraded", 0, 1
		reason = "模型答案 " + strconv.Itoa(*answer) + "，标准答案 " + strconv.Itoa(qualityCandyExpected)
		if *answer == qualityCandyExpected {
			verdict, score = "normal", 2
			reason = "模型答案与标准答案一致：" + strconv.Itoa(qualityCandyExpected)
		}
	}
	result.Source = qualityCandyVersion + ":answer_exact"
	result.Assessment = &ModelQualityAssessment{
		Version: qualityCandyVersion, Basis: "answer_exact", Confidence: confidence,
		Checks: []ModelQualityCheck{{ID: "answer", Score: score, Evidence: reason}},
	}
	return verdict, reason
}

// 以下自由文本解析仅用于升级前已保存、尚未评分的旧答案。
const qualityCandyNumberPattern = `(?:[0-9零一二两三四五六七八九十百]+|\(\s*[0-9零一二两三四五六七八九十百]+\s*\)|（\s*[0-9零一二两三四五六七八九十百]+\s*）)`
const qualityCandyBarePattern = `(` + qualityCandyNumberPattern + `)\s*(?:颗|个)?(?:糖果)?\s*[。.!！]?`

var (
	qualityCandyMathToken   = regexp.MustCompile(`\\(?:boxed|fbox|mathbf|mathrm|mathit|mathsf|boldsymbol|bm|text|textrm|textbf)\s*\{|[{}]`)
	qualityCandyMathSpace   = regexp.MustCompile(`\\(?:[,;:! ]|quad\b|qquad\b|thinspace\b)`)
	qualityCandyUnit        = regexp.MustCompile(`^(?:(?:个|颗)(?:糖果)?|糖果)$`)
	qualityCandyDisplay     = regexp.MustCompile(`(?m)^[ \t]*\[\s*\n[ \t]*(` + qualityCandyBarePattern + `)\s*\n[ \t]*\][ \t]*\r?$`)
	qualityCandyAnswer      = regexp.MustCompile(`(?i)^((?:(?:因此|所以|故|综上所述|综上|由此可知|总之)[，,:： ]*)?)((?:最终|最后)?(?:答案|结论)(?:应该是|应为|是|为)?|(?:所求(?:的)?)?(?:最少|最小|至少)(?:需要|要)?(?:取出|抽取|取|拿出)?(?:的)?(?:(?:总数|数量)(?:应该是|应为|是|为)?)?|the (?:final )?answer is|minimum is)([ ：:=]*)(?:需要|取出|抽取|取)?\s*(` + qualityCandyNumberPattern + `)?(.*)$`)
	qualityCandyBare        = regexp.MustCompile(`^` + qualityCandyBarePattern + `$`)
	qualityCandyAlternative = regexp.MustCompile(`(?:^|[，,])\s*(?:或|还是|也可能)`)
	qualityCandyTail        = regexp.MustCompile(`^\s*(?:颗|个)?(?:糖果)?\s*(?:[.!！]?$|[，,。；;：:].*)$`)
	qualityCandyShapeCount  = regexp.MustCompile(`^\s*(?:颗|个)\s*(?:圆形|五角星形)`)
	qualityCandyProofSum    = regexp.MustCompile(`^[0-9]+(?:\s*\+\s*[0-9]+)+\s*=\s*[0-9]+\s*(?:颗|个)?(?:糖果)?\s*[.!！]?$`)
)

// 按成对的排版命令展开数字或单位。算式、多个数字和未闭合的公式原样交给判定器。
func qualityCandyPlainMath(text string) string {
	text = qualityCandyMathSpace.ReplaceAllString(text, " ")
	var out strings.Builder
	start, depth, cursor := 0, 0, 0
	for _, token := range qualityCandyMathToken.FindAllStringIndex(text, -1) {
		switch text[token[0]] {
		case '\\':
			if depth == 0 {
				start = token[0]
			}
			depth++
			continue
		case '{':
			// 未识别的命令可能改变数值，如 \sqrt，不能当作排版去掉。
			depth = 0
			continue
		}
		if depth == 0 {
			continue
		}
		depth--
		if depth != 0 {
			continue
		}
		plain := qualityCandyMathToken.ReplaceAllString(text[start:token[1]], " ")
		plain = strings.Join(strings.Fields(plain), " ")
		if !qualityCandyBare.MatchString(plain) && !qualityCandyUnit.MatchString(plain) {
			continue
		}
		out.WriteString(text[cursor:start])
		// 保留相邻数字的边界，避免把两个独立的数字拼成一个答案。
		out.WriteByte(' ')
		out.WriteString(plain)
		out.WriteByte(' ')
		cursor = token[1]
	}
	out.WriteString(text[cursor:])
	return out.String()
}

// 只识别明确结论或独立答案，不把证明中出现的 21 当作答对。
func qualityCandyFinalAnswer(text string) (int, bool) {
	text = strings.Map(func(r rune) rune {
		if r >= '０' && r <= '９' {
			return r - '０' + '0'
		}
		return r
	}, text)
	text = strings.ReplaceAll(text, `\\`, `\`)
	text = strings.NewReplacer("*", "", "_", "", "`", "", "$", "", `\(`, "", `\)`, "", `\[`, "", `\]`, "").Replace(text)
	text = qualityCandyPlainMath(text)
	text = qualityCandyDisplay.ReplaceAllString(text, "$1")
	answer, priority, found, ambiguous := 0, 0, false, false
	continuationRank := 0
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '。' || r == '；' || r == ';' })
	for i, line := range lines {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		line = strings.TrimPrefix(line, "- ")
		if line == "" {
			continue
		}
		candidate, rank, declared, header := "", 1, false, false
		if match := qualityCandyAnswer.FindStringSubmatch(line); match != nil {
			prefix, number, tail := match[2], match[4], match[5]
			// 无数字时必须有明确声明边界，不能把“最少性证明”等标题当作答案。
			if number == "" && strings.TrimSpace(tail) != "" && match[3] == "" && !strings.HasSuffix(prefix, "是") && !strings.HasSuffix(prefix, "为") && !strings.HasPrefix(tail, "不是") {
				continue
			}
			// 只忽略证明中的分项下界，结论引导词和显式总数声明仍参与冲突判断。
			partialBound := strings.HasPrefix(prefix, "至少") && !strings.Contains(prefix, "总数") && !strings.Contains(prefix, "数量")
			if match[1] == "" && partialBound && qualityCandyShapeCount.MatchString(tail) {
				continue
			}
			// 只识别证明中加法等式的语法，不求值；最终声明和综上等收束结论仍须明确整数。
			if partialBound && continuationRank == 0 {
				lead := strings.TrimRight(match[1], "，,:： ")
				if lead == "" || lead == "因此" || lead == "所以" || lead == "故" {
					expression := strings.TrimSpace(number + tail)
					if expression == "" {
						// 跨行证明须在处理标题前识别，避免先清除已有的明确答案。
						for _, next := range lines[i+1:] {
							expression = strings.TrimSpace(next)
							if expression != "" {
								break
							}
						}
					}
					if qualityCandyProofSum.MatchString(expression) {
						continue
					}
				}
			}
			// “最终答案：最少取21个”包含两层声明，保留外层最终答案的优先级。
			if number == "" {
				if nested := qualityCandyAnswer.FindStringSubmatch(strings.TrimSpace(tail)); nested != nil {
					prefix += nested[2]
					number, tail = nested[4], nested[5]
					if nested[1] != "" {
						rank = 2
					}
				}
			}
			declared = true
			if match[1] != "" || strings.Contains(prefix, "最终") || strings.Contains(prefix, "最后") || strings.Contains(prefix, "数量") || strings.Contains(prefix, "总数") || strings.Contains(strings.ToLower(prefix), "final") {
				rank = 2
			}
			header = number == "" && strings.TrimSpace(tail) == ""
			if qualityCandyTail.MatchString(tail) && !qualityCandyAlternative.MatchString(tail) {
				candidate = number
			}
		} else if match := qualityCandyBare.FindStringSubmatch(line); match != nil && (i == 0 || i == len(lines)-1 || continuationRank > 0) {
			candidate, declared = match[1], true
			if continuationRank > 0 {
				rank = continuationRank
			}
		} else if continuationRank > 0 {
			rank, declared = continuationRank, true
		}
		continuationRank = 0
		if !declared || rank < priority {
			continue
		}
		if rank > priority {
			found, ambiguous, priority = false, false, rank
		}
		if header {
			continuationRank = rank
			continue
		}
		value, ok := qualityCandyNumber(candidate)
		if !ok {
			// 显式结论无法解析时保留歧义，不能退回较早出现的正确数字。
			ambiguous = true
			continue
		}
		if found && value != answer {
			ambiguous = true
		}
		answer, found = value, true
	}
	return answer, found && !ambiguous && continuationRank == 0
}

func qualityCandyNumber(text string) (int, bool) {
	// 前置模式只接受包住整数的成对括号，不能把“2(1)”等表达式拼成21。
	text = strings.Trim(text, "()（） \t\r\n")
	if value, err := strconv.Atoi(text); err == nil {
		return value, true
	}
	// 本题数量有限，只支持常见的两位中文整数，复杂表达保留为无法判定。
	digits := map[string]int{"零": 0, "一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9}
	text = strings.ReplaceAll(text, "两", "二")
	if value, ok := digits[text]; ok {
		return value, true
	}
	parts := strings.Split(text, "十")
	if len(parts) != 2 {
		return 0, false
	}
	tens, units := 1, 0
	var ok bool
	if parts[0] != "" {
		tens, ok = digits[parts[0]]
		if !ok || tens == 0 {
			return 0, false
		}
	}
	if parts[1] != "" {
		units, ok = digits[parts[1]]
		if !ok || units == 0 {
			return 0, false
		}
	}
	return tens*10 + units, true
}

func assessQualityCandy(result *ModelQualityResult) (string, string) {
	answer, ok := qualityCandyFinalAnswer(result.Answer)
	verdict, score, confidence := "unknown", 1, 0.0
	reason := "本地答案核对：未识别到唯一明确的最终答案，无法判定；不使用模型裁判"
	if ok {
		confidence = 1
		verdict, score = "degraded", 0
		reason = "本地答案核对：最终答案为" + strconv.Itoa(answer) + "，正确答案为21"
		if answer == 21 {
			verdict, score = "normal", 2
			reason = "本地答案核对：最终答案21正确；不评价证明、不使用模型裁判"
		}
	}
	result.Source = qualityBenchmarkVersion + ":answer_exact"
	result.Assessment = &ModelQualityAssessment{Version: qualityBenchmarkVersion + ":answer-exact-v1", Basis: "answer_exact", Confidence: confidence, Checks: []ModelQualityCheck{{ID: "answer", Score: score, Evidence: reason}}}
	return verdict, reason
}
