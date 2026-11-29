// The Farbwerk tab of aquapx-settings-qt: one panel per RGB output with its mode, colours
// (colour wheel, RGB, hex, palette, brightness), strip type, gradient range and fading effect.
// Mode and colours are page-set lighting (settings "lighting", key "fwN"); the range is
// "farbwerk", strip type and fading "farbwerk_options". See internal/aqua/settings.go.
#pragma once

#include <QCheckBox>
#include <QComboBox>
#include <QDoubleSpinBox>
#include <QFrame>
#include <QImage>
#include <QGridLayout>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QMouseEvent>
#include <QPainter>
#include <QPainterPath>
#include <QPushButton>
#include <QRegularExpression>
#include <QRegularExpressionValidator>
#include <QTabWidget>
#include <QVBoxLayout>
#include <QWidget>

#include <algorithm>
#include <cmath>
#include <functional>
#include <optional>
#include <vector>

struct ModeInfo {
    QString name, label;
    int minColours = 0, maxColours = 0;
};

static double hueOf(const QColor &c)
{
    const double h = c.hsvHueF();
    return h < 0 ? 0 : h; // achromatic colours have no hue
}

// ---------------------------------------------------------------------------------------------
// ColourWheel: hue around the circle, saturation from the centre. For two-colour modes an outer
// ring shows the gradient from colour 1 to colour 2.

class ColourWheel : public QWidget
{
public:
    std::function<void(double hue, double sat)> onPick;

    explicit ColourWheel(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumSize(220, 220);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Expanding);
        setCursor(Qt::CrossCursor);
    }

    void setColours(const QColor &c1, std::optional<QColor> c2, int selected)
    {
        c1_ = c1;
        c2_ = c2;
        selected_ = selected;
        update();
    }

    QSize sizeHint() const override { return {280, 280}; }
    bool hasHeightForWidth() const override { return true; }
    int heightForWidth(int w) const override { return w; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPointF c = centre();
        const double r = radius();

        if (wheel_.size() != size() * devicePixelRatioF())
            renderWheel();
        p.drawImage(rect(), wheel_);

        // Outer ring: faint all round; the colour 1 -> colour 2 gradient for two-colour modes.
        const double ringR = r + kGap + kRing / 2;
        p.setPen(QPen(palette().color(QPalette::Mid), kRing, Qt::SolidLine, Qt::FlatCap));
        p.drawEllipse(c, ringR, ringR);
        if (c2_) {
            const double h1 = hueOf(c1_) * 360, h2 = hueOf(*c2_) * 360;
            double span = h2 - h1;
            if (span > 180)
                span -= 360;
            if (span < -180)
                span += 360;
            const int steps = 72;
            const QRectF ring(c.x() - ringR, c.y() - ringR, 2 * ringR, 2 * ringR);
            for (int i = 0; i < steps; i++) {
                const double t = i / double(steps - 1);
                const QColor col = QColor::fromRgbF(c1_.redF() + (c2_->redF() - c1_.redF()) * t,
                                                    c1_.greenF() + (c2_->greenF() - c1_.greenF()) * t,
                                                    c1_.blueF() + (c2_->blueF() - c1_.blueF()) * t);
                p.setPen(QPen(col, kRing, Qt::SolidLine, Qt::FlatCap));
                // Qt arcs: 1/16 degree, counter-clockwise from 3 o'clock, like the hues.
                const double a = h1 + span * i / steps;
                const double len = span / steps;
                p.drawArc(ring, int(std::round(a * 16)), int(std::round((len + (len >= 0 ? 0.6 : -0.6)) * 16)));
            }
            ringDot(p, c, ringR, h1, c1_, selected_ == 0);
            ringDot(p, c, ringR, h2, *c2_, selected_ == 1);
        }

        // Markers for the colours on the wheel.
        marker(p, c, r, c1_, selected_ == 0 || !c2_);
        if (c2_)
            marker(p, c, r, *c2_, selected_ == 1);
    }

    void mousePressEvent(QMouseEvent *e) override { pick(e->position()); }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (e->buttons() & Qt::LeftButton)
            pick(e->position());
    }
    void resizeEvent(QResizeEvent *) override { wheel_ = QImage(); }

private:
    static constexpr double kRing = 10, kGap = 6;

    QPointF centre() const { return QPointF(width() / 2.0, height() / 2.0); }
    double radius() const { return std::min(width(), height()) / 2.0 - kRing - kGap - 4; }

    void renderWheel()
    {
        const qreal dpr = devicePixelRatioF();
        wheel_ = QImage(size() * dpr, QImage::Format_ARGB32_Premultiplied);
        wheel_.setDevicePixelRatio(dpr);
        wheel_.fill(Qt::transparent);
        QPainter p(&wheel_);
        p.setRenderHint(QPainter::Antialiasing);
        const QPointF c = centre();
        const double r = radius();
        QConicalGradient hue(c, 0);
        for (int i = 0; i <= 12; i++) {
            const double t = i / 12.0;
            hue.setColorAt(t, QColor::fromHsvF(std::min(t, 0.9999), 1, 1));
        }
        p.setPen(Qt::NoPen);
        p.setBrush(hue);
        p.drawEllipse(c, r, r);
        QRadialGradient white(c, r);
        white.setColorAt(0, QColor(255, 255, 255, 255));
        white.setColorAt(1, QColor(255, 255, 255, 0));
        p.setBrush(white);
        p.drawEllipse(c, r, r);
    }

    static QPointF at(const QPointF &c, double r, double hue, double sat)
    {
        const double a = hue * 2 * M_PI;
        return QPointF(c.x() + std::cos(a) * sat * r, c.y() - std::sin(a) * sat * r);
    }

    void marker(QPainter &p, const QPointF &c, double r, const QColor &col, bool selected) const
    {
        const QPointF pt = at(c, r, hueOf(col), col.hsvSaturationF());
        const double rad = selected ? 8 : 5;
        p.setBrush(Qt::NoBrush);
        p.setPen(QPen(Qt::black, 3));
        p.drawEllipse(pt, rad, rad);
        p.setPen(QPen(Qt::white, 1.5));
        p.drawEllipse(pt, rad, rad);
    }

    void ringDot(QPainter &p, const QPointF &c, double ringR, double hueDeg, const QColor &col, bool selected) const
    {
        const QPointF pt = at(c, ringR, hueDeg / 360, 1);
        p.setPen(QPen(selected ? palette().color(QPalette::Text) : QColor(0, 0, 0, 160), selected ? 2.5 : 1.5));
        p.setBrush(col);
        p.drawEllipse(pt, kRing / 2 + 2, kRing / 2 + 2);
    }

    void pick(const QPointF &pos)
    {
        if (!isEnabled() || !onPick)
            return;
        const QPointF c = centre();
        const double dx = pos.x() - c.x(), dy = c.y() - pos.y();
        double a = std::atan2(dy, dx) / (2 * M_PI);
        if (a < 0)
            a += 1;
        onPick(std::min(a, 0.9999), std::clamp(std::hypot(dx, dy) / radius(), 0.0, 1.0));
    }

    QImage wheel_;
    QColor c1_ = Qt::white;
    std::optional<QColor> c2_;
    int selected_ = 0;
};

// ---------------------------------------------------------------------------------------------
// BrightnessBar: black to the colour at full brightness; click or drag to set the brightness.

class BrightnessBar : public QWidget
{
public:
    std::function<void(double value)> onPick;

    explicit BrightnessBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(22);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    }
    void setColour(const QColor &c)
    {
        colour_ = c;
        update();
    }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QRectF bar(6, 4, width() - 12, 12);
        QLinearGradient g(bar.topLeft(), bar.topRight());
        g.setColorAt(0, Qt::black);
        g.setColorAt(1, QColor::fromHsvF(hueOf(colour_), colour_.hsvSaturationF(), 1));
        p.setPen(QPen(palette().color(QPalette::Mid), 1));
        p.setBrush(g);
        p.drawRoundedRect(bar, 3, 3);
        const double x = bar.left() + bar.width() * colour_.valueF();
        QPolygonF tri;
        tri << QPointF(x, bar.bottom() - 2) << QPointF(x - 5, bar.bottom() + 6) << QPointF(x + 5, bar.bottom() + 6);
        p.setPen(QPen(Qt::black, 1));
        p.setBrush(palette().color(QPalette::Text));
        p.drawPolygon(tri);
    }
    void mousePressEvent(QMouseEvent *e) override { pick(e->position().x()); }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (e->buttons() & Qt::LeftButton)
            pick(e->position().x());
    }

private:
    void pick(double x)
    {
        if (isEnabled() && onPick)
            onPick(std::clamp((x - 6) / (width() - 12), 0.0, 1.0));
    }
    QColor colour_ = Qt::white;
};

// ---------------------------------------------------------------------------------------------
// SwatchGrid: a palette of preset colours, two columns.

class SwatchGrid : public QWidget
{
public:
    std::function<void(const QColor &)> onPick;

    explicit SwatchGrid(QWidget *parent = nullptr) : QWidget(parent)
    {
        // Black and white, then hues in steps around the wheel: a full and a lighter row each.
        colours_ = {Qt::black, Qt::white};
        for (int i = 0; i < 15; i++) {
            const double h = i / 15.0;
            colours_.push_back(QColor::fromHsvF(h, 1, 1));
            colours_.push_back(QColor::fromHsvF(std::fmod(h + 1.0 / 30, 1.0), 0.85, 1));
        }
        setFixedSize(2 * kCell + 3, rows() * kCell + rows() - 1);
        setCursor(Qt::PointingHandCursor);
    }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        for (int i = 0; i < int(colours_.size()); i++)
            p.fillRect(cell(i), colours_[i]);
    }
    void mousePressEvent(QMouseEvent *e) override
    {
        if (!isEnabled() || !onPick)
            return;
        for (int i = 0; i < int(colours_.size()); i++)
            if (cell(i).contains(e->position().toPoint()))
                onPick(colours_[i]);
    }

private:
    static constexpr int kCell = 16;
    int rows() const { return (int(colours_.size()) + 1) / 2; }
    QRect cell(int i) const { return QRect((i % 2) * (kCell + 3), (i / 2) * (kCell + 1), kCell, kCell); }
    std::vector<QColor> colours_;
};

// ---------------------------------------------------------------------------------------------
// OutputPanel: one Farbwerk RGB output.

class OutputPanel : public QWidget
{
public:
    std::function<void()> onChanged;          // any edit (for "Unsaved changes")
    std::function<void(int from)> onCopyFrom; // copy another output's panel into this one

    OutputPanel(int n, QWidget *parent = nullptr) : QWidget(parent), n_(n)
    {
        own_ = new QCheckBox(QStringLiteral("Set mode and colours here (CoolerControl's lighting setting for this "
                                            "output is ignored)"));
        mode_ = new QComboBox;
        strip_ = new QComboBox;
        strip_->addItem(QStringLiteral("12V, Green, Red, Blue"), QStringLiteral("grb"));
        strip_->addItem(QStringLiteral("12V, Blue, Red, Green"), QStringLiteral("brg"));
        copyFrom_ = new QComboBox;
        for (int k = 1; k <= 4; k++)
            if (k != n)
                copyFrom_->addItem(QStringLiteral("RGB Output %1").arg(k), k);
        auto *copy = new QPushButton(QStringLiteral("Copy"));

        which_ = new QComboBox;
        which_->addItem(QStringLiteral("Colour 1 (cold)"));
        which_->addItem(QStringLiteral("Colour 2 (hot)"));
        for (auto **s : {&r_, &g_, &b_}) {
            *s = new QDoubleSpinBox;
            (*s)->setRange(0, 100);
            (*s)->setDecimals(1);
            (*s)->setSuffix(QStringLiteral(" %"));
            (*s)->setKeyboardTracking(false);
        }
        hex_ = new QLineEdit;
        hex_->setValidator(new QRegularExpressionValidator(
            QRegularExpression(QStringLiteral("#?[0-9A-Fa-f]{0,6}")), hex_));
        hex_->setMaximumWidth(90);
        wheel_ = new ColourWheel;
        bright_ = new QDoubleSpinBox;
        bright_->setRange(0, 100);
        bright_->setDecimals(1);
        bright_->setSuffix(QStringLiteral(" %"));
        bright_->setKeyboardTracking(false);
        brightBar_ = new BrightnessBar;
        swatches_ = new SwatchGrid;
        preview_ = new QFrame;
        preview_->setFixedSize(36, 36);
        preview_->setFrameShape(QFrame::Box);
        source_ = new QLabel;
        from_ = new QDoubleSpinBox;
        to_ = new QDoubleSpinBox;
        for (auto *s : {from_, to_}) {
            s->setRange(0, 300);
            s->setDecimals(1);
            s->setSuffix(QStringLiteral(" °C"));
            s->setKeyboardTracking(false);
        }
        fading_ = new QCheckBox(QStringLiteral("Fading effect"));
        auto *notYet = new QLabel(QStringLiteral("Refresh speed, low-pass filter and optimised colours aren't "
                                                 "decoded yet, so they keep aquasuite's settings."));
        notYet->setWordWrap(true);
        notYet->setForegroundRole(QPalette::PlaceholderText);

        // Layout: top row; left (colour fields), centre (wheel + brightness), palette, right.
        auto *top = new QHBoxLayout;
        top->addWidget(mode_, 2);
        top->addSpacing(12);
        top->addWidget(new QLabel(QStringLiteral("Strip type")));
        top->addWidget(strip_, 1);
        top->addSpacing(12);
        top->addWidget(new QLabel(QStringLiteral("Copy settings from")));
        top->addWidget(copyFrom_);
        top->addWidget(copy);

        auto *left = new QGridLayout;
        left->addWidget(which_, 0, 0, 1, 2);
        left->addWidget(new QLabel(QStringLiteral("R")), 1, 0);
        left->addWidget(r_, 1, 1);
        left->addWidget(new QLabel(QStringLiteral("G")), 2, 0);
        left->addWidget(g_, 2, 1);
        left->addWidget(new QLabel(QStringLiteral("B")), 3, 0);
        left->addWidget(b_, 3, 1);
        left->addWidget(new QLabel(QStringLiteral("#")), 4, 0);
        left->addWidget(hex_, 4, 1);
        left->setRowStretch(5, 1);

        auto *centre = new QVBoxLayout;
        centre->addWidget(wheel_, 1);
        auto *brightRow = new QHBoxLayout;
        brightRow->addWidget(new QLabel(QStringLiteral("Brightness")));
        brightRow->addWidget(bright_);
        brightRow->addWidget(brightBar_, 1);
        centre->addLayout(brightRow);

        auto *right = new QGridLayout;
        right->addWidget(preview_, 0, 0);
        right->addWidget(source_, 0, 1, 1, 3);
        right->addWidget(new QLabel(QStringLiteral("Gradient from")), 1, 0, 1, 1);
        right->addWidget(from_, 1, 1);
        right->addWidget(new QLabel(QStringLiteral("to")), 1, 2);
        right->addWidget(to_, 1, 3);
        right->addWidget(fading_, 2, 0, 1, 4);
        right->addWidget(notYet, 3, 0, 1, 4);
        right->setRowStretch(4, 1);
        rangeLabel_ = qobject_cast<QLabel *>(right->itemAtPosition(1, 0)->widget());
        toLabel_ = qobject_cast<QLabel *>(right->itemAtPosition(1, 2)->widget());

        auto *body = new QHBoxLayout;
        body->addLayout(left);
        body->addLayout(centre, 1);
        body->addWidget(swatches_, 0, Qt::AlignTop);
        body->addSpacing(8);
        body->addLayout(right, 1);

        auto *v = new QVBoxLayout(this);
        v->addWidget(own_);
        v->addLayout(top);
        v->addLayout(body, 1);

        // Wiring.
        connect(own_, &QCheckBox::toggled, this, [this] { refresh(); changed(); });
        connect(mode_, &QComboBox::currentIndexChanged, this, [this] {
            if (colourCount() < 2)
                sel_ = 0;
            refresh();
            changed();
        });
        connect(strip_, &QComboBox::currentIndexChanged, this, [this] { changed(); });
        connect(fading_, &QCheckBox::toggled, this, [this] { changed(); });
        connect(from_, &QDoubleSpinBox::valueChanged, this, [this] { changed(); });
        connect(to_, &QDoubleSpinBox::valueChanged, this, [this] { changed(); });
        connect(copy, &QPushButton::clicked, this, [this] {
            if (onCopyFrom)
                onCopyFrom(copyFrom_->currentData().toInt());
        });
        connect(which_, &QComboBox::currentIndexChanged, this, [this](int i) {
            sel_ = std::clamp(i, 0, 1);
            refresh();
        });
        auto fromRgb = [this] {
            setSelected(QColor::fromRgbF(r_->value() / 100, g_->value() / 100, b_->value() / 100));
        };
        connect(r_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(g_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(b_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(hex_, &QLineEdit::editingFinished, this, [this] {
            QString t = hex_->text().trimmed();
            if (!t.startsWith(QLatin1Char('#')))
                t.prepend(QLatin1Char('#'));
            const QColor c(t);
            if (c.isValid() && t.size() == 7)
                setSelected(c);
            else
                refresh();
        });
        wheel_->onPick = [this](double h, double s) {
            setSelected(QColor::fromHsvF(h, s, col_[sel_].valueF() > 0 ? col_[sel_].valueF() : 1));
        };
        connect(bright_, &QDoubleSpinBox::valueChanged, this, [this](double v) {
            const QColor c = col_[sel_];
            setSelected(QColor::fromHsvF(hueOf(c), c.hsvSaturationF(), v / 100));
        });
        brightBar_->onPick = [this](double v) {
            const QColor c = col_[sel_];
            setSelected(QColor::fromHsvF(hueOf(c), c.hsvSaturationF(), v));
        };
        swatches_->onPick = [this](const QColor &c) { setSelected(c); };
        refresh();
    }

    // setModes fills the mode list (from the plugin's output list).
    void setModes(const std::vector<ModeInfo> &modes)
    {
        modes_ = modes;
        const QSignalBlocker b(mode_);
        const QString cur = mode_->currentData().toString();
        mode_->clear();
        for (const ModeInfo &m : modes_)
            mode_->addItem(m.label, m.name);
        const int i = mode_->findData(cur);
        mode_->setCurrentIndex(i >= 0 ? i : std::max(0, mode_->findData(QStringLiteral("static"))));
    }

    void load(const QJsonObject &settings)
    {
        const QString key = QString::number(n_);
        const QJsonObject l = settings.value(QStringLiteral("lighting")).toObject().value(QStringLiteral("fw") + key).toObject();
        const QJsonArray r = settings.value(QStringLiteral("farbwerk")).toObject().value(key).toArray();
        const QJsonObject o = settings.value(QStringLiteral("farbwerk_options")).toObject().value(key).toObject();
        const QSignalBlocker b1(own_), b2(mode_), b3(strip_), b4(fading_), b5(from_), b6(to_);
        own_->setChecked(!l.isEmpty());
        if (!l.isEmpty()) {
            const int i = mode_->findData(l.value(QStringLiteral("mode")).toString());
            if (i >= 0)
                mode_->setCurrentIndex(i);
            const QJsonArray cs = l.value(QStringLiteral("colors")).toArray();
            for (int k = 0; k < 2 && k < cs.size(); k++) {
                const QColor c(cs.at(k).toString());
                if (c.isValid())
                    col_[k] = c;
            }
        }
        range_ = r;
        from_->setValue(r.size() == 2 ? r.at(0).toDouble() : 0);
        to_->setValue(r.size() == 2 ? r.at(1).toDouble() : 0);
        const int si = strip_->findData(o.value(QStringLiteral("strip")).toString(QStringLiteral("grb")));
        strip_->setCurrentIndex(si >= 0 ? si : 0);
        fading_->setChecked(o.value(QStringLiteral("fading")).toBool());
        sel_ = 0;
        refresh();
    }

    void setReadings(const QJsonObject &readings)
    {
        readings_ = readings;
        refreshSource();
    }

    // collect writes this output's settings into out; problems go into bad.
    void collect(QJsonObject &out, QStringList &bad) const
    {
        const QString key = QString::number(n_);
        QJsonObject lighting = out.value(QStringLiteral("lighting")).toObject();
        if (own_->isChecked()) {
            QJsonArray cs;
            for (int k = 0; k < colourCount(); k++)
                cs.append(col_[k].name(QColor::HexRgb));
            lighting.insert(QStringLiteral("fw") + key,
                            QJsonObject{{QStringLiteral("mode"), mode_->currentData().toString()},
                                        {QStringLiteral("colors"), cs}});
        } else {
            lighting.remove(QStringLiteral("fw") + key);
        }
        if (lighting.isEmpty())
            out.remove(QStringLiteral("lighting"));
        else
            out.insert(QStringLiteral("lighting"), lighting);

        QJsonObject ranges = out.value(QStringLiteral("farbwerk")).toObject();
        const double from = from_->value(), to = to_->value();
        const bool unchanged = range_.size() == 2 && range_.at(0).toDouble() == from && range_.at(1).toDouble() == to;
        if (!unchanged && !(from == 0 && to == 0)) {
            if (to > from)
                ranges.insert(key, QJsonArray{from, to});
            else
                bad << QStringLiteral("RGB Output %1 gradient (from must be below to)").arg(n_);
        }
        if (!ranges.isEmpty())
            out.insert(QStringLiteral("farbwerk"), ranges);

        QJsonObject opts = out.value(QStringLiteral("farbwerk_options")).toObject();
        opts.insert(key, QJsonObject{{QStringLiteral("strip"), strip_->currentData().toString()},
                                     {QStringLiteral("fading"), fading_->isChecked()}});
        out.insert(QStringLiteral("farbwerk_options"), opts);
    }

    // copyFrom takes another panel's mode, colours, strip type, range and fading.
    void copyFrom(const OutputPanel &o)
    {
        const QSignalBlocker b1(own_), b2(mode_), b3(strip_), b4(fading_), b5(from_), b6(to_);
        own_->setChecked(o.own_->isChecked());
        mode_->setCurrentIndex(o.mode_->currentIndex());
        strip_->setCurrentIndex(o.strip_->currentIndex());
        fading_->setChecked(o.fading_->isChecked());
        from_->setValue(o.from_->value());
        to_->setValue(o.to_->value());
        col_[0] = o.col_[0];
        col_[1] = o.col_[1];
        sel_ = 0;
        refresh();
        changed();
    }

private:
    const ModeInfo *mode() const
    {
        const QString name = mode_->currentData().toString();
        for (const ModeInfo &m : modes_)
            if (m.name == name)
                return &m;
        return nullptr;
    }
    int colourCount() const
    {
        const ModeInfo *m = mode();
        return m ? std::min(m->maxColours, 2) : 0;
    }
    // The reading a temperature mode follows (key in the socket's readings), or "".
    QString sourceKey() const
    {
        const QString m = mode_->currentData().toString();
        if (m == QLatin1String("cputemp") || m == QLatin1String("gputemp"))
            return m;
        if (m.startsWith(QLatin1String("sensor")))
            return QStringLiteral("fwsensor") + m.mid(6);
        return {};
    }

    void changed()
    {
        if (onChanged)
            onChanged();
    }

    void setSelected(const QColor &c)
    {
        col_[sel_] = c.toRgb();
        refresh();
        changed();
    }

    // refresh shows the current state in every control.
    void refresh()
    {
        const bool own = own_->isChecked();
        const int count = colourCount();
        const bool temp = !sourceKey().isEmpty();
        mode_->setEnabled(own);
        for (QWidget *w : std::initializer_list<QWidget *>{which_, r_, g_, b_, hex_, wheel_, bright_, brightBar_, swatches_})
            w->setEnabled(own && count > 0);
        which_->setVisible(count == 2);
        for (QWidget *w : std::initializer_list<QWidget *>{from_, to_, rangeLabel_, toLabel_})
            w->setVisible(temp);

        const QColor c = col_[sel_];
        const QSignalBlocker b1(which_), b2(r_), b3(g_), b4(b_), b5(bright_);
        which_->setCurrentIndex(sel_);
        r_->setValue(c.redF() * 100);
        g_->setValue(c.greenF() * 100);
        b_->setValue(c.blueF() * 100);
        hex_->setText(c.name(QColor::HexRgb).toUpper().mid(1));
        bright_->setValue(c.valueF() * 100);
        brightBar_->setColour(c);
        wheel_->setColours(col_[0], count == 2 ? std::optional<QColor>(col_[1]) : std::nullopt, sel_);
        preview_->setStyleSheet(QStringLiteral("background: %1;").arg(count > 0 ? c.name() : QStringLiteral("transparent")));
        refreshSource();
    }

    void refreshSource()
    {
        const QString k = sourceKey();
        if (k.isEmpty()) {
            source_->setText(own_->isChecked() ? QString() : QStringLiteral("Mode and colours follow CoolerControl."));
            return;
        }
        const QJsonObject r = readings_.value(k).toObject();
        const QJsonValue v = r.value(QStringLiteral("value"));
        source_->setText(QStringLiteral("Source: %1: %2")
                             .arg(r.value(QStringLiteral("label")).toString(k),
                                  v.isDouble() ? QStringLiteral("%1 °C").arg(v.toDouble(), 0, 'f', 1)
                                               : QStringLiteral("no reading")));
    }

    int n_;
    std::vector<ModeInfo> modes_;
    QColor col_[2] = {QColor(Qt::blue), QColor(Qt::red)};
    int sel_ = 0;
    QJsonArray range_;
    QJsonObject readings_;

    QCheckBox *own_, *fading_;
    QComboBox *mode_, *strip_, *copyFrom_, *which_;
    QDoubleSpinBox *r_, *g_, *b_, *bright_, *from_, *to_;
    QLineEdit *hex_;
    ColourWheel *wheel_;
    BrightnessBar *brightBar_;
    SwatchGrid *swatches_;
    QFrame *preview_;
    QLabel *source_, *rangeLabel_ = nullptr, *toLabel_ = nullptr;
};

// ---------------------------------------------------------------------------------------------
// FarbwerkPage: the four output panels.

class FarbwerkPage : public QWidget
{
public:
    std::function<void()> onChanged;

    explicit FarbwerkPage(QWidget *parent = nullptr) : QWidget(parent)
    {
        auto *tabs = new QTabWidget;
        for (int n = 1; n <= 4; n++) {
            auto *p = new OutputPanel(n);
            p->onChanged = [this] {
                if (onChanged)
                    onChanged();
            };
            p->onCopyFrom = [this, p](int from) {
                if (from >= 1 && from <= 4)
                    p->copyFrom(*panels_[from - 1]);
            };
            panels_.push_back(p);
            tabs->addTab(p, QStringLiteral("RGB Output %1").arg(n));
        }
        auto *v = new QVBoxLayout(this);
        v->setContentsMargins(0, 0, 0, 0);
        v->addWidget(tabs);
    }

    // setOutputs takes the plugin's output list ("outputs" from the settings socket).
    void setOutputs(const QJsonArray &outputs)
    {
        for (const QJsonValue &ov : outputs) {
            const QJsonObject o = ov.toObject();
            const QString key = o.value(QStringLiteral("key")).toString();
            if (!key.startsWith(QLatin1String("fw")))
                continue;
            const int n = key.mid(2).toInt();
            if (n < 1 || n > 4)
                continue;
            std::vector<ModeInfo> modes;
            for (const QJsonValue &mv : o.value(QStringLiteral("modes")).toArray()) {
                const QJsonObject m = mv.toObject();
                modes.push_back({m.value(QStringLiteral("name")).toString(), m.value(QStringLiteral("label")).toString(),
                                 m.value(QStringLiteral("min")).toInt(), m.value(QStringLiteral("max")).toInt()});
            }
            panels_[n - 1]->setModes(modes);
        }
    }
    void load(const QJsonObject &settings)
    {
        for (OutputPanel *p : panels_)
            p->load(settings);
    }
    void setReadings(const QJsonObject &readings)
    {
        for (OutputPanel *p : panels_)
            p->setReadings(readings);
    }
    void collect(QJsonObject &out, QStringList &bad) const
    {
        for (const OutputPanel *p : panels_)
            p->collect(out, bad);
    }

private:
    std::vector<OutputPanel *> panels_;
};
