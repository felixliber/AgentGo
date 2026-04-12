package cfgtype

type Main struct {
	Port    int    `mapstructure:"port"`
	AppName string `mapstructure:"appName"`
	Host    string `mapstructure:"host"`
}

type Email struct {
	Authcode string `mapstructure:"authcode"`
	Email    string `mapstructure:"email"`
}

type Redis struct {
	Port     int    `mapstructure:"port"`
	Db       int    `mapstructure:"db"`
	Host     string `mapstructure:"host"`
	Password string `mapstructure:"password"`
}

type Mysql struct {
	Port         int    `mapstructure:"port"`
	Host         string `mapstructure:"host"`
	User         string `mapstructure:"user"`
	Password     string `mapstructure:"password"`
	DatabaseName string `mapstructure:"databaseName"`
	Charset      string `mapstructure:"charset"`
}

type Jwt struct {
	Secret      string `mapstructure:"secret"`
	ExpireHours int    `mapstructure:"expire_hours"`
}

type GLM struct {
	BaseURL      string `mapstructure:"base_url"`
	APIKey       string `mapstructure:"api_key"`
	Model        string `mapstructure:"model"`
	VisionModel  string `mapstructure:"vision_model"`
}

type RabbitMQ struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	Vhost    string `mapstructure:"vhost"`
}
