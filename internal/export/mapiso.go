package export

import (
	"fmt"
	"sort"
	"strings"

	"pixelbench/internal/project"
)

// exportLayer 是按地形高度拆分后的导出图层。正交地图只有 level 0，
// 等距地图会按实际出现的层级拆成多个图层并通过 Y 偏移显示高低差。
type exportLayer struct {
	layer project.MapLayer
	level int
}

func isometric(m project.GameMap) bool {
	return m.Orientation == project.MapOrientationIsometric
}

// tilesetCell 返回图集的源切片尺寸；等距原生图集为 2:1，方形图集沿用 tileSize。
func tilesetCell(m project.GameMap, set project.MapTileset) (int, int) {
	w := set.TileWidth
	h := set.TileHeight
	if w <= 0 || h <= 0 {
		size := set.TileSize
		if size <= 0 {
			size = m.TileSize
		}
		return size, size
	}
	return w, h
}

func terrainLevels(m project.GameMap) map[[2]int]int {
	levels := make(map[[2]int]int, len(m.Heights))
	for _, item := range m.Heights {
		if item.Level > 0 {
			levels[[2]int{item.X, item.Y}] = item.Level
		}
	}
	return levels
}

// exportLayers 把每个图块图层按地形层级拆分。正交地图保持原图层，
// 因此导出结果与旧版本逐字节一致。
func exportLayers(m project.GameMap) []exportLayer {
	out := make([]exportLayer, 0, len(m.Layers))
	if !isometric(m) {
		for _, layer := range m.Layers {
			out = append(out, exportLayer{layer: layer, level: 0})
		}
		return out
	}
	levels := terrainLevels(m)
	for _, layer := range m.Layers {
		if layer.Type == project.MapLayerObject {
			continue
		}
		byLevel := map[int][]project.MapTile{}
		for _, tile := range layer.Tiles {
			level := levels[[2]int{tile.X, tile.Y}]
			byLevel[level] = append(byLevel[level], tile)
		}
		keys := make([]int, 0, len(byLevel))
		for level := range byLevel {
			keys = append(keys, level)
		}
		sort.Ints(keys)
		for _, level := range keys {
			copied := layer
			copied.Tiles = byLevel[level]
			copied.ID = fmt.Sprintf("%s@z%d", layer.ID, level)
			copied.Name = fmt.Sprintf("%s z%d", layer.Name, level)
			out = append(out, exportLayer{layer: copied, level: level})
		}
		if len(byLevel) == 0 {
			// 空图层也要保留，维持原有图层顺序与语义。
			out = append(out, exportLayer{layer: layer, level: 0})
		}
	}
	if len(out) == 0 {
		for _, layer := range m.Layers {
			out = append(out, exportLayer{layer: layer, level: 0})
		}
	}
	return out
}

// derivedMap 返回用于导出 JSON 的副本：等距地图的图层已按层级拆分，
// 这样 Godot 装载脚本无需改动即可读到派生图层。
func derivedMap(m project.GameMap) project.GameMap {
	if !isometric(m) {
		return m
	}
	layers := make([]project.MapLayer, 0, len(m.Layers))
	for _, item := range exportLayers(m) {
		if item.layer.Type == project.MapLayerObject {
			continue
		}
		layers = append(layers, item.layer)
	}
	// 保留对象图层本身（没有图块），避免下游按类型查找时缺失。
	for _, layer := range m.Layers {
		if layer.Type == project.MapLayerObject {
			layers = append(layers, layer)
		}
	}
	copied := m
	copied.Layers = layers
	return copied
}

// heightMarkers 输出 Tiled 的 heights 对象组内容（不含外层标签）。
func heightMarkers(m project.GameMap, tileW, tileH int) string {
	if !isometric(m) || len(m.Heights) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf(" <objectgroup id=\"%d\" name=\"heights\">\n", len(m.Layers)+2))
	index := 0
	for _, item := range m.Heights {
		if item.Level <= 0 {
			continue
		}
		index++
		// 菱形中心像素坐标：(x-y)*tileW/2, (x+y)*tileH/2
		px := float64(item.X-item.Y) * float64(tileW) / 2
		py := float64(item.X+item.Y) * float64(tileH) / 2
		b.WriteString(fmt.Sprintf("  <object id=\"h%d\" name=\"height\" x=\"%g\" y=\"%g\">\n", index, px, py))
		b.WriteString("   <properties>\n")
		b.WriteString(fmt.Sprintf("    <property name=\"x\" type=\"int\" value=\"%d\"/>\n", item.X))
		b.WriteString(fmt.Sprintf("    <property name=\"y\" type=\"int\" value=\"%d\"/>\n", item.Y))
		b.WriteString(fmt.Sprintf("    <property name=\"level\" type=\"int\" value=\"%d\"/>\n", item.Level))
		b.WriteString("   </properties>\n")
		b.WriteString("  </object>\n")
	}
	b.WriteString(" </objectgroup>\n")
	return b.String()
}
