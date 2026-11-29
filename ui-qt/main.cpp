// aquapx-settings-qt: a standalone Qt6 window for aquapx's ranges (Blend modes, the devices'
// sensor modes, Farbwerk temperature modes). It talks to the plugin over its settings socket
// (/run/aquapx-ui.sock; see internal/service/uisock.go): one JSON object per line each way.
//
// Each row has a range bar: the range drawn on a scale, with the live sensor reading marked
// where the plugin knows which sensor the output follows.

#include <QApplication>
#include <QCheckBox>
#include <QDoubleSpinBox>
#include <QFile>
#include <QGridLayout>
#include <QGroupBox>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLinearGradient>
#include <QLocalSocket>
#include <QPainter>
#include <QPainterPath>
#include <QPushButton>
#include <QScrollArea>
#include <QTimer>
#include <QVBoxLayout>
#include <QWidget>

#include <algorithm>
#include <cmath>
#include <optional>
#include <vector>

// ---------------------------------------------------------------------------------------------
// Settings socket

static QString socketPath()
{
    const QString env = qEnvironmentVariable("AQUAPX_UI_SOCKET");
    if (!env.isEmpty())
        return env;
    // The host path, then the host path as a distrobox container sees it.
    for (const QString &p : {QStringLiteral("/run/aquapx-ui.sock"),
                             QStringLiteral("/run/host/run/aquapx-ui.sock")}) {
        if (QFile::exists(p))
            return p;
    }
    return QStringLiteral("/run/aquapx-ui.sock");
}

// call sends one request and returns the response, or an error message in *err.
static std::optional<QJsonObject> call(const QJsonObject &req, QString *err)
{
    QLocalSocket s;
    s.connectToServer(socketPath());
    if (!s.waitForConnected(2000)) {
        *err = QStringLiteral("Can't reach the aquapx plugin (%1). Is CoolerControl running with "
                              "aquapx installed?")
                   .arg(s.errorString());
        return std::nullopt;
    }
    s.write(QJsonDocument(req).toJson(QJsonDocument::Compact) + '\n');
    if (!s.waitForBytesWritten(2000)) {
        *err = s.errorString();
        return std::nullopt;
    }
    while (!s.canReadLine()) {
        if (!s.waitForReadyRead(5000)) {
            *err = QStringLiteral("No answer from the aquapx plugin");
            return std::nullopt;
        }
    }
    QJsonParseError pe;
    const QJsonDocument doc = QJsonDocument::fromJson(s.readLine(), &pe);
    if (pe.error != QJsonParseError::NoError || !doc.isObject()) {
        *err = QStringLiteral("Bad answer from the aquapx plugin");
        return std::nullopt;
    }
    const QJsonObject resp = doc.object();
    if (!resp.value(QStringLiteral("ok")).toBool()) {
        *err = resp.value(QStringLiteral("error")).toString(QStringLiteral("Request failed"));
        return std::nullopt;
    }
    return resp;
}

// ---------------------------------------------------------------------------------------------
// Range bar

// RangeBar draws [from, to] on a scale from 0, coloured cold to hot, with the live reading
// marked when there is one.
class RangeBar : public QWidget
{
public:
    explicit RangeBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(34);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    }

    void setRange(double from, double to)
    {
        from_ = from;
        to_ = to;
        update();
    }
    void setReading(std::optional<double> value, const QString &unit)
    {
        value_ = value;
        unit_ = unit;
        update();
    }

    QSize sizeHint() const override { return {240, 34}; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();

        // Scale: 0 to a little past the highest of the range and the reading.
        double top = std::max(to_, 1.0);
        if (value_)
            top = std::max(top, *value_);
        top *= 1.2;
        const QRectF track(4, 8, width() - 8, 8);
        auto x = [&](double v) { return track.left() + track.width() * std::clamp(v / top, 0.0, 1.0); };

        QPainterPath trackPath;
        trackPath.addRoundedRect(track, 4, 4);
        p.fillPath(trackPath, pal.color(QPalette::Mid));

        if (to_ > from_) {
            const QRectF span(x(from_), track.top(), x(to_) - x(from_), track.height());
            QLinearGradient g(span.topLeft(), span.topRight());
            g.setColorAt(0, QColor(0x3a, 0x7b, 0xd5)); // cold
            g.setColorAt(1, QColor(0xe0, 0x5a, 0x2b)); // hot
            QPainterPath spanPath;
            spanPath.addRoundedRect(span, 4, 4);
            p.fillPath(spanPath, g);
        }

        if (value_) {
            const double vx = x(*value_);
            p.setPen(QPen(pal.color(QPalette::Text), 2));
            p.drawLine(QPointF(vx, track.top() - 5), QPointF(vx, track.bottom() + 5));
            QFont f = font();
            if (f.pointSizeF() > 0)
                f.setPointSizeF(f.pointSizeF() * 0.85);
            p.setFont(f);
            const QString text = QStringLiteral("%1 %2").arg(*value_, 0, 'f', 1).arg(unit_);
            const QFontMetrics fm(f);
            const double tw = fm.horizontalAdvance(text);
            const double tx = std::max(0.0, std::min(vx - tw / 2, width() - tw));
            p.drawText(QPointF(tx, track.bottom() + 5 + fm.ascent()), text);
        }
    }

private:
    double from_ = 0, to_ = 0;
    std::optional<double> value_;
    QString unit_;
};

// ---------------------------------------------------------------------------------------------
// Window

struct Row {
    QString section; // "blend", "sensor", "farbwerk"
    QString key;     // "d5pump", "1", ...
    QDoubleSpinBox *from = nullptr;
    QDoubleSpinBox *to = nullptr;
    QCheckBox *useDefault = nullptr; // Blend rows only
    RangeBar *bar = nullptr;
    QLabel *note = nullptr;
    QJsonArray original; // the range as loaded, to tell what changed
};

class Window : public QWidget
{
public:
    Window()
    {
        setWindowTitle(QStringLiteral("aquapx settings"));
        resize(780, 760);

        auto *content = new QWidget;
        auto *v = new QVBoxLayout(content);

        v->addWidget(section(QStringLiteral("Blend modes"),
                             QStringLiteral("The range a Blend mode spreads its colours across, in the unit of "
                                            "its sensor. \"Default\" uses that sensor's default range."),
                             QStringLiteral("blend"),
                             {{"d5pump", "D5 Next pump ring"},
                              {"d5rgbpx", "D5 Next RGBpx LED"},
                              {"leakshield", "LEAKSHIELD"}},
                             1, 100000));
        v->addWidget(section(QStringLiteral("Sensor modes (on the device)"),
                             QStringLiteral("The range of the devices' own sensor modes, stored on the device. "
                                            "D5 Next: water °C. LEAKSHIELD: rpm (pump speed) or mbar (pressure)."),
                             QStringLiteral("sensor"),
                             {{"d5pump", "D5 Next pump ring"},
                              {"d5rgbpx", "D5 Next RGBpx LED"},
                              {"leakshield", "LEAKSHIELD"}},
                             0, 65535));
        v->addWidget(section(QStringLiteral("Farbwerk temperature modes"),
                             QStringLiteral("Each output's temperature range in °C: its first colour at From, its "
                                            "second at To. 0–0 means not set."),
                             QStringLiteral("farbwerk"),
                             {{"1", "RGB Output 1"}, {"2", "RGB Output 2"}, {"3", "RGB Output 3"}, {"4", "RGB Output 4"}},
                             1, 300));
        v->addStretch();

        auto *scroll = new QScrollArea;
        scroll->setWidgetResizable(true);
        scroll->setWidget(content);

        auto *save = new QPushButton(QStringLiteral("Save"));
        save->setDefault(true);
        auto *reload = new QPushButton(QStringLiteral("Reload"));
        status_ = new QLabel;
        status_->setWordWrap(true);
        auto *bar = new QHBoxLayout;
        bar->addWidget(save);
        bar->addWidget(reload);
        bar->addWidget(status_, 1);

        auto *outer = new QVBoxLayout(this);
        outer->addWidget(scroll, 1);
        outer->addLayout(bar);

        connect(save, &QPushButton::clicked, this, [this] { saveSettings(); });
        connect(reload, &QPushButton::clicked, this, [this] { load(); });

        // Keep the readings live without touching what's being edited.
        auto *timer = new QTimer(this);
        connect(timer, &QTimer::timeout, this, [this] { refreshReadings(); });
        timer->start(2000);

        load();
    }

private:
    QGroupBox *section(const QString &title, const QString &help, const QString &name,
                       const std::vector<std::pair<const char *, const char *>> &rows, int decimals,
                       double max)
    {
        auto *box = new QGroupBox(title);
        auto *v = new QVBoxLayout(box);
        auto *helpLabel = new QLabel(help);
        helpLabel->setWordWrap(true);
        helpLabel->setForegroundRole(QPalette::PlaceholderText);
        v->addWidget(helpLabel);

        auto *grid = new QGridLayout;
        grid->addWidget(new QLabel(QStringLiteral("<b>Output</b>")), 0, 0);
        grid->addWidget(new QLabel(QStringLiteral("<b>From</b>")), 0, 1);
        grid->addWidget(new QLabel(QStringLiteral("<b>To</b>")), 0, 2);
        int r = 1;
        for (const auto &[key, label] : rows) {
            Row row;
            row.section = name;
            row.key = QString::fromLatin1(key);
            row.from = spin(decimals, max);
            row.to = spin(decimals, max);
            row.bar = new RangeBar;
            row.note = new QLabel;
            row.note->setForegroundRole(QPalette::PlaceholderText);
            grid->addWidget(new QLabel(QString::fromUtf8(label)), r, 0);
            grid->addWidget(row.from, r, 1);
            grid->addWidget(row.to, r, 2);
            if (name == QLatin1String("blend")) {
                row.useDefault = new QCheckBox(QStringLiteral("Default"));
                grid->addWidget(row.useDefault, r, 3);
            }
            grid->addWidget(row.bar, r, 4);
            grid->addWidget(row.note, r + 1, 1, 1, 4);
            rows_.push_back(row);
            r += 2;
        }
        grid->setColumnStretch(4, 1);
        v->addLayout(grid);

        // Wire the rows added for this section. The handlers look rows up by index, so rows_
        // growing (and moving) as later sections are added doesn't matter.
        for (size_t i = 0; i < rows_.size(); i++) {
            if (rows_[i].section != name)
                continue;
            auto update = [this, i] { updateBar(rows_[i]); };
            connect(rows_[i].from, &QDoubleSpinBox::valueChanged, this, update);
            connect(rows_[i].to, &QDoubleSpinBox::valueChanged, this, update);
            if (rows_[i].useDefault) {
                connect(rows_[i].useDefault, &QCheckBox::toggled, this, [this, i](bool on) {
                    rows_[i].from->setEnabled(!on);
                    rows_[i].to->setEnabled(!on);
                    updateBar(rows_[i]);
                });
            }
        }
        return box;
    }

    static QDoubleSpinBox *spin(int decimals, double max)
    {
        auto *s = new QDoubleSpinBox;
        s->setDecimals(decimals);
        s->setRange(0, max);
        s->setSingleStep(decimals == 0 ? 1 : 0.5);
        s->setKeyboardTracking(false);
        return s;
    }

    // The Blend source an output is following now, if any.
    QString activeSource(const Row &row) const
    {
        if (row.section == QLatin1String("blend"))
            return blend_.value(row.key).toString();
        if (row.section == QLatin1String("sensor") && row.key.startsWith(QLatin1String("d5")))
            return QStringLiteral("water"); // the D5 Next's sensor modes follow the water temperature
        return {};
    }

    void updateBar(Row &row)
    {
        const QString src = activeSource(row);
        const QJsonObject reading = readings_.value(src).toObject();
        std::optional<double> value;
        if (!src.isEmpty() && reading.value(QStringLiteral("value")).isDouble())
            value = reading.value(QStringLiteral("value")).toDouble();
        const QString unit = reading.value(QStringLiteral("unit")).toString();

        double from = row.from->value(), to = row.to->value();
        if (row.useDefault && row.useDefault->isChecked() && !src.isEmpty()) {
            from = reading.value(QStringLiteral("from")).toDouble();
            to = reading.value(QStringLiteral("to")).toDouble();
        }
        row.bar->setRange(from, to);
        row.bar->setReading(value, unit);

        if (row.section == QLatin1String("blend")) {
            row.note->setText(src.isEmpty()
                                  ? QStringLiteral("Not in a Blend mode right now.")
                                  : QStringLiteral("Following %1 (%2)")
                                        .arg(reading.value(QStringLiteral("label")).toString(), unit));
        } else if (row.section == QLatin1String("sensor") && !src.isEmpty()) {
            row.note->setText(QStringLiteral("Water temperature"));
        }
    }

    void status(const QString &text, bool error = false)
    {
        status_->setText(text);
        QPalette p = status_->palette();
        p.setColor(QPalette::WindowText, error ? QColor(0xd9, 0x4b, 0x4b) : palette().color(QPalette::WindowText));
        status_->setPalette(p);
    }

    void load()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp) {
            status(err, true);
            return;
        }
        settings_ = resp->value(QStringLiteral("settings")).toObject();
        readings_ = resp->value(QStringLiteral("readings")).toObject();
        blend_ = resp->value(QStringLiteral("blend")).toObject();
        for (Row &row : rows_) {
            const QJsonArray r = settings_.value(row.section).toObject().value(row.key).toArray();
            row.original = r;
            const QSignalBlocker b1(row.from), b2(row.to);
            if (r.size() == 2) {
                row.from->setValue(r.at(0).toDouble());
                row.to->setValue(r.at(1).toDouble());
            } else {
                row.from->setValue(0);
                row.to->setValue(0);
            }
            if (row.useDefault) {
                row.useDefault->setChecked(r.size() != 2);
                row.from->setEnabled(r.size() == 2);
                row.to->setEnabled(r.size() == 2);
            }
            updateBar(row);
        }
        status(QStringLiteral("Loaded."));
    }

    void refreshReadings()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp)
            return; // the next Save or Reload reports it
        readings_ = resp->value(QStringLiteral("readings")).toObject();
        blend_ = resp->value(QStringLiteral("blend")).toObject();
        for (Row &row : rows_)
            updateBar(row);
    }

    void saveSettings()
    {
        QJsonObject out = settings_;
        QStringList bad;
        for (const Row &row : rows_) {
            QJsonObject sec = out.value(row.section).toObject();
            const double from = row.from->value(), to = row.to->value();
            const bool unchanged = row.original.size() == 2 && row.original.at(0).toDouble() == from &&
                                   row.original.at(1).toDouble() == to;
            if (row.useDefault && row.useDefault->isChecked()) {
                sec.remove(row.key);
            } else if (unchanged) {
                // Leave it as loaded (this includes a Farbwerk output's unset 0-0).
            } else if (from == 0 && to == 0) {
                // 0-0 means not set: nothing to save (e.g. a device that isn't connected).
                sec.remove(row.key);
            } else if (!(to > from)) {
                bad << QStringLiteral("%1 %2").arg(row.section, row.key);
                continue;
            } else {
                sec.insert(row.key, QJsonArray{from, to});
            }
            if (sec.isEmpty())
                out.remove(row.section);
            else
                out.insert(row.section, sec);
        }
        if (!bad.isEmpty()) {
            status(QStringLiteral("From must be below To: %1").arg(bad.join(QStringLiteral(", "))), true);
            return;
        }
        QString err;
        const QJsonObject req{{QStringLiteral("op"), QStringLiteral("set")}, {QStringLiteral("settings"), out}};
        if (!call(req, &err)) {
            status(err, true);
            return;
        }
        load();
        status(QStringLiteral("Saved. The plugin applies it within a few seconds."));
    }

    std::vector<Row> rows_;
    QJsonObject settings_, readings_, blend_;
    QLabel *status_ = nullptr;
};

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    QApplication::setApplicationName(QStringLiteral("aquapx-settings-qt"));
    QApplication::setDesktopFileName(QStringLiteral("aquapx-settings-qt"));
    Window w;
    w.show();
    return app.exec();
}
