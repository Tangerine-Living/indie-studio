package project

import "time"

// SchemaVersion 是当前磁盘上的项目 schema 版本。它独立于
// 应用程序版本。
const SchemaVersion = 1

// 任务状态。
const (
	QuestBacklog = "backlog"
	QuestTodo    = "todo"
	QuestDoing   = "doing"
	QuestReview  = "review"
	QuestDone    = "done"
)

// 任务类型。
const (
	QuestTypeAsset     = "asset"
	QuestTypeCode      = "code"
	QuestTypeDesign    = "design"
	QuestTypeAudio     = "audio"
	QuestTypeMarketing = "marketing"
)

// 优先级。
const (
	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"
)

// 素材状态。
const (
	AssetDraft      = "draft"
	AssetReview     = "review"
	AssetApproved   = "approved"
	AssetDeprecated = "deprecated"
)

// 素材类型。
const (
	AssetSprite   = "sprite"
	AssetBuilding = "building"
	AssetTile     = "tile"
	AssetProp     = "prop"
	AssetUI       = "ui"
	AssetFX       = "fx"
	AssetOther    = "other"
)

// 仪表盘上显示的制作阶段。
const (
	StageConcept    = "concept"
	StagePrototype  = "prototype"
	StageProduction = "production"
	StagePolish     = "polish"
	StageRelease    = "release"
)

// Project 是 project.json 的内容。
type Project struct {
	SchemaVersion int         `json:"schemaVersion"`
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	CreatedAt     time.Time   `json:"createdAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
	Engine        string      `json:"engine"`
	Stage         string      `json:"stage"`
	CoverAssetID  string      `json:"coverAssetId,omitempty"`
	Settings      Settings    `json:"settings"`
	Members       []Member    `json:"members"`
	Milestones    []Milestone `json:"milestones"`
}

// Settings 保存项目级的默认设置。
type Settings struct {
	TileSize         int               `json:"tileSize"`
	DefaultPaletteID string            `json:"defaultPaletteId"`
	PixelScale       int               `json:"pixelScale"`
	UILanguage       string            `json:"uiLanguage"`
	Template         string            `json:"template,omitempty"`
	StyleGuide       StyleGuide        `json:"styleGuide"`
	Generation       GenerationProfile `json:"generation,omitempty"`
	// VersionLimit 限制每个素材保留的版本数量。nil 表示
	// 使用默认值；0 表示不限制。超出上限的版本会移入回收站。
	VersionLimit *int `json:"versionLimit,omitempty"`
}

// DefaultVersionLimit 在项目早于该设置存在时使用。
const DefaultVersionLimit = 20

// VersionLimitValue 解析实际生效的上限：0 表示不限制。
func (s Settings) VersionLimitValue() int {
	if s.VersionLimit == nil {
		return DefaultVersionLimit
	}
	if *s.VersionLimit <= 0 {
		return 0
	}
	return *s.VersionLimit
}

// GenerationProfile 保存生成相关的项目设置。模型内置且固定，
// 这里只保留提示词触发词与基准种子。
type GenerationProfile struct {
	Trigger string `json:"trigger,omitempty"`
	Seed    int64  `json:"seed,omitempty"`
}

// StyleGuide 会注入 AI 提示词，并由后处理
// 流水线使用。
type StyleGuide struct {
	// StyleID records an explicitly selected template; an empty anchor still disables it.
	StyleID        string `json:"styleId,omitempty"`
	Perspective    string `json:"perspective"`
	Outline        string `json:"outline"`
	Light          string `json:"light"`
	MaxColors      int    `json:"maxColors"`
	NegativePrompt string `json:"negativePrompt,omitempty"`
	// StylePrompt 是用户书写的锚点，会追加到每个 AI 草稿提示词中。
	StylePrompt string `json:"stylePrompt,omitempty"`
}

// Member 是本地的、无需账号的项目成员。
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// Milestone 是项目级的交付目标。
type Milestone struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	DueAt string `json:"dueAt,omitempty"`
	Done  bool   `json:"done"`
}

// Session 是一个项目及其磁盘上的路径。
type Session struct {
	Path    string  `json:"path"`
	Project Project `json:"project"`
}

// RecentProject 是全局最近项目列表中的一条记录。
type RecentProject struct {
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	LastOpenedAt time.Time `json:"lastOpenedAt"`
}

// CreateOptions 是新建项目向导传来的请求。
type CreateOptions struct {
	ParentDir string `json:"parentDir"`
	Name      string `json:"name"`
	Engine    string `json:"engine"`
	TileSize  int    `json:"tileSize"`
	Template  string `json:"template"`
	PaletteID string `json:"paletteId"`
}

// Quest 是项目中的任务或委托。任务可以携带素材
// 需求，并链接到生成的素材。
type Quest struct {
	SchemaVersion int        `json:"schemaVersion"`
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	Type          string     `json:"type"`
	Status        string     `json:"status"`
	Priority      string     `json:"priority"`
	Assignee      string     `json:"assignee,omitempty"`
	StartAt       string     `json:"startAt,omitempty"`
	DueAt         string     `json:"dueAt,omitempty"`
	Description   string     `json:"description,omitempty"`
	Brief         QuestBrief `json:"brief"`
	Acceptance    []string   `json:"acceptance"`
	Links         QuestLinks `json:"links"`
	Comments      []Comment  `json:"comments"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// QuestBrief 是用于启动生成任务的素材需求。
type QuestBrief struct {
	AssetType  string   `json:"assetType"`
	TileSize   int      `json:"tileSize"`
	PaletteID  string   `json:"paletteId"`
	Style      string   `json:"style"`
	References []string `json:"references"`
	Prompt     string   `json:"prompt"`
}

// QuestLinks 将任务与产出内容连接起来。
type QuestLinks struct {
	AssetIDs []string `json:"assetIds"`
	MapIDs   []string `json:"mapIds"`
	URLs     []string `json:"urls"`
}

// Comment 是任务上的一条本地评论。
type Comment struct {
	At     time.Time `json:"at"`
	Author string    `json:"author"`
	Text   string    `json:"text"`
}

// Asset 是素材库中的一条记录。实际文件位于
// asset.json 旁边。
type Asset struct {
	SchemaVersion  int            `json:"schemaVersion"`
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Type           string         `json:"type"`
	Tags           []string       `json:"tags"`
	Status         string         `json:"status"`
	Dimensions     Dimensions     `json:"dimensions"`
	Pivot          Point          `json:"pivot"`
	PaletteID      string         `json:"paletteId"`
	QuestIDs       []string       `json:"questIds"`
	License        string         `json:"license"`
	Source         AssetSource    `json:"source"`
	SourceHash     string         `json:"sourceHash,omitempty"`
	CurrentVersion string         `json:"currentVersion,omitempty"`
	Versions       []AssetVersion `json:"versions"`
	Animation      *Animation     `json:"animation,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

// Dimensions 是像素尺寸。
type Dimensions struct {
	W int `json:"w"`
	H int `json:"h"`
}

// Point 是以像素为单位的支点或锚点。
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// AssetSource 记录素材的来源。
type AssetSource struct {
	Kind     string `json:"kind"` // imported | generated | procedural
	Provider string `json:"provider,omitempty"`
	Workflow string `json:"workflow,omitempty"`
}

// AssetVersion 是不可变的生成或编辑结果。
type AssetVersion struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Hash      string    `json:"hash"`
	MetaFile  string    `json:"metaFile"`
	Size      int64     `json:"size"`
}

// Animation 描述素材的帧序列与图集布局。
type Animation struct {
	FPS         int      `json:"fps"`
	Loop        bool     `json:"loop"`
	Tags        []string `json:"tags"`
	FrameWidth  int      `json:"frameWidth,omitempty"`
	FrameHeight int      `json:"frameHeight,omitempty"`
	FrameCount  int      `json:"frameCount,omitempty"`
	Columns     int      `json:"columns,omitempty"`
	// FrameDurations 是每帧的停留时长，以毫秒为单位。为空时
	// 使用由 FPS 推导出的均匀时长。
	FrameDurations []int `json:"frameDurations,omitempty"`
}

// Palette 是固定的调色板。
type Palette struct {
	SchemaVersion int      `json:"schemaVersion"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Colors        []string `json:"colors"`
	Source        string   `json:"source,omitempty"`
	Locked        bool     `json:"locked"`
}

// 地图图层类型。图块图层承载稀疏图块；对象图层保存
// 对象，碰撞图块标记实心地面。
const (
	MapGround      = "ground"
	MapDecoration  = "decoration"
	MapBuilding    = "building"
	MapRoof        = "roof"
	MapLayerObject = "object"
	MapCollision   = "collision"
	MapLight       = "light"
)

// 地图对象种类。
const (
	MapObjectSpawn    = "spawn"
	MapObjectNPC      = "npc"
	MapObjectChest    = "chest"
	MapObjectTrigger  = "trigger"
	MapObjectBuilding = "building"
	MapObjectProp     = "prop"
)

// 地图投影方向。空值按正交处理，旧地图无需迁移。
const (
	MapOrientationOrthogonal = "orthogonal"
	MapOrientationIsometric  = "isometric"
)

// MapHeight 是单个格子的地形高度（整数层级，0 表示平地）。
type MapHeight struct {
	X     int `json:"x"`
	Y     int `json:"y"`
	Level int `json:"level"`
}

// GameMap 是一张 2.5D 俯视地图，存储于 maps/<id>.map.json。
type GameMap struct {
	SchemaVersion int          `json:"schemaVersion"`
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	TileSize      int          `json:"tileSize"`
	Width         int          `json:"width"`
	Height        int          `json:"height"`
	Tilesets      []MapTileset `json:"tilesets"`
	Layers        []MapLayer   `json:"layers"`
	Objects       []MapObject  `json:"objects"`
	// Orientation 为空表示正交；isometric 使用 2:1 菱形投影。
	Orientation string `json:"orientation,omitempty"`
	// Heights 是地形高度的稀疏列表，只保存 level > 0 的格子。
	Heights []MapHeight `json:"heights,omitempty"`
	// Settings 保存渲染与导出默认值。
	Settings  MapSettings `json:"settings"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// IsIsometric 报告地图是否使用等距投影。
func (m GameMap) IsIsometric() bool {
	return m.Orientation == MapOrientationIsometric
}

// MapSummary 是列表数据；完整的图块数据按需加载。
type MapSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TileSize  int       `json:"tileSize"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// MapTileset 指向地图使用的一个素材图集。
type MapTileset struct {
	ID        string `json:"id"`
	AssetID   string `json:"assetId"`
	TileSize  int    `json:"tileSize"`
	Columns   int    `json:"columns"`
	TileCount int    `json:"tileCount"`
	// SideTile 是绘制悬崖侧面时使用的图块序号（0 基）；nil 表示未设置。
	SideTile *int `json:"sideTile,omitempty"`
	// 等距地图的图集按 2:1 菱形切格；正交地图留空按 TileSize 方形处理。
	TileWidth  int `json:"tileWidth,omitempty"`
	TileHeight int `json:"tileHeight,omitempty"`
}

// MapLayer 是单个图块或元数据图层。图块位置是稀疏的：只
// 存储已绘制的格子，这让 git diff 保持易读。
type MapLayer struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Type      string       `json:"type"`
	Elevation int          `json:"elevation"`
	Visible   bool         `json:"visible"`
	Opacity   float64      `json:"opacity"`
	Autotile  *MapAutotile `json:"autotile,omitempty"`
	Tiles     []MapTile    `json:"tiles"`
}

// MapAutotile 记录地形图层绘制时使用的变体族。
type MapAutotile struct {
	Set  int    `json:"set"`
	Base int    `json:"base"`
	Mode string `json:"mode"` // 16 | 47
}

// MapTile 是单个已绘制的格子。Set 索引 Tilesets；Tile 从 0 开始计数。
type MapTile struct {
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Set    int  `json:"set"`
	Tile   int  `json:"tile"`
	FlipH  bool `json:"flipH,omitempty"`
	FlipV  bool `json:"flipV,omitempty"`
	Rotate int  `json:"rotate,omitempty"` // 0 | 90 | 180 | 270
}

// MapObject 是出生点、NPC、宝箱、触发器、建筑或道具。
type MapObject struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	X          float64           `json:"x"` // 以格为单位，左上角
	Y          float64           `json:"y"`
	W          float64           `json:"w"`
	H          float64           `json:"h"`
	Elevation  int               `json:"elevation"`
	YSort      bool              `json:"ySort"`
	RoofFade   bool              `json:"roofFade"`
	Solid      bool              `json:"solid"`
	AssetID    string            `json:"assetId,omitempty"`
	Color      string            `json:"color,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
}

// MapSettings 保存地图级的渲染与导出默认值。
type MapSettings struct {
	YSort      bool   `json:"ySort"`
	RoofFade   bool   `json:"roofFade"`
	HeightStep int    `json:"heightStep"`
	Ambient    string `json:"ambient"`
}

// 设定库中的实体种类。
const (
	EntityWorld     = "world"
	EntityStory     = "story"
	EntityCharacter = "character"
	EntityPlace     = "place"
	EntityFaction   = "faction"
	EntityItem      = "item"
	EntityEvent     = "event"
	EntityTerm      = "term"
)

// Entity 状态描述一条设定的确定程度。
const (
	EntityIdea   = "idea"
	EntityDraft  = "draft"
	EntityStable = "stable"
)

// Entity 是一条世界观设定：角色、地点、阵营、物品、
// 事件或术语。实体之间按 ID 相互引用，并链接描绘它们的
// 素材与地图。
type Entity struct {
	SchemaVersion int              `json:"schemaVersion"`
	ID            string           `json:"id"`
	Kind          string           `json:"kind"`
	Name          string           `json:"name"`
	Status        string           `json:"status"`
	Aliases       []string         `json:"aliases"`
	Summary       string           `json:"summary"`
	Body          string           `json:"body"`
	Tags          []string         `json:"tags"`
	Fields        []EntityField    `json:"fields"`
	Relations     []EntityRelation `json:"relations"`
	AssetIDs      []string         `json:"assetIds"`
	MapIDs        []string         `json:"mapIds"`
	// ArtPrompt 是用户确认的提示词，该条目的每次生成都会复用，
	// 以保持角色外观在多次运行间稳定。
	ArtPrompt string    `json:"artPrompt,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// EntityField 是一条自由形式的键值事实，如年龄或都城。
type EntityField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// EntityRelation 指向另一个实体。Label 是作者书写的
// 关系（"父亲"、"效忠于"、"位于"），因此不需要固定的词汇表。
type EntityRelation struct {
	EntityID string `json:"entityId"`
	Label    string `json:"label"`
}
