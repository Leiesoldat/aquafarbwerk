// The "Select LED mode" dialog, after aquasuite's: one card per mode with its name, a one-line
// description and an animated LED row, so the modes can be told apart before choosing. Modes
// aquapx can't offer (aquasuite streams their data from the PC) are listed grayed out at the end.
#pragma once

#include "effects.h"

#include <QDialog>
#include <QDialogButtonBox>
#include <QFrame>
#include <QHBoxLayout>
#include <QLabel>
#include <QMouseEvent>
#include <QPushButton>
#include <QScrollArea>
#include <QVBoxLayout>

#include <functional>
#include <vector>

struct PickerMode {
    QString name, label, desc;
    QString section;          // a heading above the first mode of a group ("" for none)
    bool available = true;    // false: shown grayed out, can't be chosen
    QString unavailableWhy;   // shown instead of the description when unavailable
};

class ModeCard : public QFrame
{
public:
    std::function<void()> onClick, onDoubleClick;

    ModeCard(const PickerMode &m, QWidget *parent = nullptr) : QFrame(parent), available_(m.available)
    {
        setFrameShape(QFrame::StyledPanel);
        setObjectName(QStringLiteral("modeCard")); // for the style sheet (no Q_OBJECT, so no class selector)
        setCursor(available_ ? Qt::PointingHandCursor : Qt::ForbiddenCursor);
        auto *title = new QLabel(m.label);
        QFont bf = title->font();
        bf.setBold(true);
        title->setFont(bf);
        auto *desc = new QLabel(m.available ? m.desc : m.unavailableWhy);
        desc->setForegroundRole(QPalette::PlaceholderText);
        desc->setWordWrap(true);
        auto *strip = new EffectStrip(24, 9);
        strip->setEffect(m.name, fx::demoColor(m.name));
        strip->setDimmed(!m.available);
        auto *top = new QHBoxLayout;
        top->addWidget(title, 1);
        top->addWidget(strip, 0, Qt::AlignRight | Qt::AlignVCenter);
        auto *v = new QVBoxLayout(this);
        v->setContentsMargins(10, 6, 10, 6);
        v->setSpacing(2);
        v->addLayout(top);
        v->addWidget(desc);
        if (!m.available) {
            title->setEnabled(false);
            desc->setEnabled(false);
        }
        setMinimumHeight(54);
        setSelected(false);
    }

    void setSelected(bool on)
    {
        selected_ = on;
        const QColor hl = palette().color(QPalette::Highlight);
        setStyleSheet(on ? QStringLiteral("#modeCard { border: 2px solid %1; border-radius: 6px; }").arg(hl.name())
                         : QStringLiteral("#modeCard { border: 1px solid palette(mid); border-radius: 6px; }"));
    }

protected:
    void mousePressEvent(QMouseEvent *e) override
    {
        if (available_ && e->button() == Qt::LeftButton && onClick)
            onClick();
    }
    void mouseDoubleClickEvent(QMouseEvent *e) override
    {
        if (available_ && e->button() == Qt::LeftButton && onDoubleClick)
            onDoubleClick();
    }

private:
    bool available_, selected_ = false;
};

class ModePicker : public QDialog
{
public:
    // modes: in display order; current: the selected mode's name.
    ModePicker(const QString &title, const std::vector<PickerMode> &modes, const QString &current, QWidget *parent = nullptr)
        : QDialog(parent), chosen_(current)
    {
        setWindowTitle(QStringLiteral("Select LED mode - %1").arg(title));
        auto *heading = new QLabel(QStringLiteral("Select LED mode - %1").arg(title));
        QFont hf = heading->font();
        hf.setPointSizeF(hf.pointSizeF() > 0 ? hf.pointSizeF() * 1.25 : 13);
        heading->setFont(hf);

        auto *list = new QWidget;
        auto *lv = new QVBoxLayout(list);
        lv->setSpacing(6);
        ModeCard *currentCard = nullptr;
        for (const PickerMode &m : modes) {
            if (!m.section.isEmpty()) {
                auto *s = new QLabel(m.section);
                QFont sf = s->font();
                sf.setBold(true);
                s->setFont(sf);
                s->setContentsMargins(2, 8, 0, 0);
                lv->addWidget(s);
            }
            auto *card = new ModeCard(m);
            cards_.push_back({m.name, card});
            const QString name = m.name;
            card->onClick = [this, name] { select(name); };
            card->onDoubleClick = [this, name] {
                select(name);
                accept();
            };
            if (m.name == current)
                currentCard = card;
            lv->addWidget(card);
        }
        lv->addStretch(1);
        auto *scroll = new QScrollArea;
        scroll->setWidget(list);
        scroll->setWidgetResizable(true);
        scroll->setHorizontalScrollBarPolicy(Qt::ScrollBarAlwaysOff);

        auto *buttons = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
        QObject::connect(buttons, &QDialogButtonBox::accepted, this, &QDialog::accept);
        QObject::connect(buttons, &QDialogButtonBox::rejected, this, &QDialog::reject);

        auto *v = new QVBoxLayout(this);
        v->addWidget(heading);
        v->addWidget(scroll, 1);
        v->addWidget(buttons);
        resize(520, 680);
        select(current);
        if (currentCard)
            QTimer::singleShot(0, this, [scroll, currentCard] { scroll->ensureWidgetVisible(currentCard, 0, 40); });
    }

    QString chosen() const { return chosen_; }

private:
    void select(const QString &name)
    {
        chosen_ = name;
        for (auto &[n, card] : cards_)
            card->setSelected(n == name);
    }

    QString chosen_;
    std::vector<std::pair<QString, ModeCard *>> cards_;
};
