// Package names は依存図に出すセッションの表示名を、セッションどうしで重ならないよう決める。
package names

// Assign はノード、宛先、メモの source に出すセッションの短い名前を決める。セッション名 (sessions) を使い、
// 同じ名前のセッションが複数あれば session ID の先頭を足して見分ける。名前が無ければ session ID の先頭にする。
// ids は名前を付けるセッションの session ID。
//
// 足した結果がほかのセッションの名前 (`x 11111111` という名前) や ID の先頭と重なることがあるので、重なった
// セッションだけ段を上げて (先頭を足す、ID を全部足す) 付け直し、重なりが無くなるまで繰り返す。session ID は一意なので、
// ID を全部足した名前どうしは重ならない。
func Assign(ids map[string]bool, sessions map[string]string) map[string]string {
	level := map[string]int{}
	count := map[string]int{}
	for id := range ids {
		count[sessions[id]]++
	}
	for id := range ids {
		if name := sessions[id]; name != "" && count[name] > 1 {
			level[id] = 1
		}
	}
	names := map[string]string{}
	// 1 回の繰り返しで少なくとも 1 つの段が上がり、段は ID ごとに maxNameLevel までなので、回数はこれで足りる。
	for range maxNameLevel*len(ids) + 1 {
		owners := map[string]int{}
		for id := range ids {
			names[id] = nameAt(id, sessions[id], level[id])
			owners[names[id]]++
		}
		raised := false
		for id := range ids {
			if owners[names[id]] > 1 && level[id] < maxNameLevel {
				level[id]++
				raised = true
			}
		}
		if !raised {
			break
		}
	}
	return names
}

// maxNameLevel は nameAt の最後の段 (ID を全部足す)。
const maxNameLevel = 2

// nameAt は段ごとの名前。0 は名前 (無ければ ID の先頭)、1 は名前と ID の先頭 (名前が無ければ ID)、2 は名前と ID。
func nameAt(id, name string, level int) string {
	switch {
	case name == "" && level == 0:
		return shortID(id)
	case name == "":
		return id
	case level == 0:
		return name
	case level == 1:
		return name + " " + shortID(id)
	default:
		return name + " " + id
	}
}

// shortID は session ID の先頭 8 文字 (UUID の最初の区切りまで)。
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
